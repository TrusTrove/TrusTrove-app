import { chmod, mkdir, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import { readFileSync } from "node:fs";
import { Command } from "commander";
import { API_URL_ENV_VAR, DEFAULT_API_URL, resolveApiUrl } from "../api.js";
import {
  authError,
  redactUrl,
  redactUrls,
  reportError,
  rpcError,
  usageError,
} from "../errors.js";
import { getOrCreateCommandGroup } from "./parents.js";

/**
 * Env var read for the signing secret key by default. The variable NAME is
 * configurable (`--secret-key-env MY_VAR`); the secret itself is only ever
 * read from the environment or from a file — never from a plain argument,
 * where it would land in shell history and process listings.
 */
export const DEFAULT_SECRET_KEY_ENV_VAR = "TRUSTTROVE_SECRET_KEY";

/** The ManageData key that identifies a TrusTrove auth challenge operation. */
export const CHALLENGE_OPERATION_NAME = "trusttrove auth";

/** One challenge as returned by `GET /auth`. */
export interface AuthChallenge {
  /** Base64 XDR of the server-signed challenge transaction. */
  transaction: string;
  /** Network passphrase the transaction is bound to. */
  networkPassphrase: string;
}

export interface AuthLoginOptions {
  /** Name of the environment variable holding the Stellar secret key. */
  secretKeyEnv?: string;
  /** Path to a file holding the Stellar secret key. */
  secretKeyFile?: string;
  /** Indexer API base URL. */
  apiUrl?: string;
  /** Write the JWT to this file (0600) instead of stdout. */
  output?: string;
  /** Emit the result as JSON; also makes errors JSON. */
  json?: boolean;
}

export interface AuthLoginResult {
  /** The JWT minted by the indexer for the secret key's address. */
  token: string;
  /** Redacted API base URL, for diagnostics. */
  apiUrl: string;
  /** Absolute-ish path the token was written to, when `--output` was given. */
  savedTo?: string;
}

export interface AuthLoginDependencies {
  /** Overridable for tests; defaults to the global `fetch`. */
  fetch?: typeof fetch;
  /** Derives the Stellar address (G...) from a secret key. */
  deriveAddress?: (secretKey: string) => Promise<string>;
  /** Validates the challenge locally before signing. */
  verifyChallenge?: (
    challenge: AuthChallenge,
    address: string,
  ) => Promise<void>;
  /** Signs the challenge transaction, returning its signed XDR. */
  signChallenge?: (
    transaction: string,
    networkPassphrase: string,
    secretKey: string,
  ) => Promise<string>;
}

interface ResolvedSecretKey {
  secretKey: string;
  /** Human-readable provenance used in errors and output. */
  source: string;
}

function resolveSecretKey(options: AuthLoginOptions): ResolvedSecretKey {
  const filePath = options.secretKeyFile?.trim();
  if (filePath) {
    let contents: string;
    try {
      contents = readFileSync(filePath, "utf-8");
    } catch {
      throw usageError(`Could not read the secret key file "${filePath}".`);
    }
    const secretKey = contents.trim();
    if (!secretKey) {
      throw usageError(`The secret key file "${filePath}" is empty.`);
    }
    return { secretKey, source: `file ${filePath}` };
  }

  const envName =
    (options.secretKeyEnv ?? "").trim() || DEFAULT_SECRET_KEY_ENV_VAR;
  const secretKey = (process.env[envName] ?? "").trim();
  if (!secretKey) {
    throw usageError(
      `A Stellar secret key is required. Pass --secret-key-file <path> or set the ` +
        `${envName} environment variable (use --secret-key-env <name> to read a ` +
        `different variable). The secret key is intentionally never accepted as a ` +
        `plain command argument so it cannot leak into shell history.`,
    );
  }
  return { secretKey, source: `env ${envName}` };
}

async function loadStellarSdk(): Promise<
  typeof import("@stellar/stellar-sdk")
> {
  return import("@stellar/stellar-sdk");
}

async function defaultDeriveAddress(secretKey: string): Promise<string> {
  try {
    const { Keypair } = await loadStellarSdk();
    return Keypair.fromSecret(secretKey).publicKey();
  } catch {
    throw authError(
      "Could not derive an address from the provided secret key. Check that it is a valid Stellar seed (S...).",
    );
  }
}

/**
 * Parses the challenge transaction and rejects anything that is not a
 * well-formed TrusTrove auth challenge for this address: exactly one
 * ManageData operation named "trusttrove auth", sourced from the client
 * address, inside valid time bounds.
 */
async function defaultVerifyChallenge(
  challenge: AuthChallenge,
  address: string,
): Promise<void> {
  let tx: {
    operations: Array<{
      type: string;
      name?: string;
      sourceAccount?: string;
    }>;
    timeBounds?: { minTime: number | string; maxTime: number | string };
  };
  try {
    const { TransactionBuilder } = await loadStellarSdk();
    tx = TransactionBuilder.fromXDR(
      challenge.transaction,
      challenge.networkPassphrase,
    ) as typeof tx;
  } catch {
    throw authError(
      "The auth challenge returned by the indexer is not a parseable transaction.",
    );
  }

  const fail = (detail: string) =>
    authError(`The auth challenge was rejected before signing: ${detail}`);

  if (tx.operations.length !== 1) {
    throw fail("it must contain exactly one operation");
  }
  const operation = tx.operations[0];
  if (!String(operation.type).toLowerCase().includes("managedata")) {
    throw fail("its operation must be ManageData");
  }
  if (operation.name !== CHALLENGE_OPERATION_NAME) {
    throw fail(
      `its ManageData name is "${String(operation.name)}", expected "${CHALLENGE_OPERATION_NAME}"`,
    );
  }
  if ((operation.sourceAccount ?? "") !== address) {
    throw fail(
      "its operation is not sourced from the address derived from the provided secret key",
    );
  }

  const nowSec = Math.floor(Date.now() / 1000);
  const minTime = Number(tx.timeBounds?.minTime ?? 0);
  const maxTime = Number(tx.timeBounds?.maxTime ?? 0);
  if (!Number.isFinite(maxTime) || maxTime <= nowSec) {
    throw fail("its time bounds have already expired");
  }
  if (Number.isFinite(minTime) && minTime > nowSec) {
    throw fail("its time bounds are not yet valid");
  }
}

async function defaultSignChallenge(
  transaction: string,
  networkPassphrase: string,
  secretKey: string,
): Promise<string> {
  try {
    const { Keypair, TransactionBuilder } = await loadStellarSdk();
    const keypair = Keypair.fromSecret(secretKey);
    const tx = TransactionBuilder.fromXDR(
      transaction,
      networkPassphrase,
    ) as import("@stellar/stellar-sdk").Transaction;
    tx.sign(keypair);
    return tx.toXDR();
  } catch {
    throw authError(
      "Failed to sign the auth challenge with the provided secret key.",
    );
  }
}

async function requestJson(
  url: string,
  init: RequestInit,
  apiUrl: string,
  doFetch: typeof fetch,
): Promise<unknown> {
  let response: Response;
  try {
    response = await doFetch(url, init);
  } catch (error) {
    const message = error instanceof Error ? error.message : "unknown error";
    throw rpcError(
      `Failed to reach the indexer API at ${redactUrl(apiUrl)}: ${message}`,
    );
  }

  if (response.status === 401 || response.status === 403) {
    throw authError(
      `The indexer API rejected the request (HTTP ${response.status}).`,
    );
  }
  if (!response.ok) {
    const body = await response.text().catch(() => "");
    const detail = body.trim() ? `: ${redactUrls(body.trim())}` : "";
    throw rpcError(`The indexer API returned HTTP ${response.status}${detail}`);
  }

  try {
    return await response.json();
  } catch {
    throw rpcError("The indexer API returned invalid JSON.");
  }
}

function parseChallenge(payload: unknown): AuthChallenge {
  const body =
    payload && typeof payload === "object"
      ? (payload as Record<string, unknown>)
      : {};
  const transaction =
    typeof body.transaction === "string" ? body.transaction : "";
  const networkPassphrase =
    typeof body.network_passphrase === "string" ? body.network_passphrase : "";
  if (!transaction || !networkPassphrase) {
    throw rpcError(
      "Unexpected response from the indexer API: missing challenge transaction.",
    );
  }
  return { transaction, networkPassphrase };
}

function parseToken(payload: unknown): string {
  const body =
    payload && typeof payload === "object"
      ? (payload as Record<string, unknown>)
      : {};
  const token = typeof body.token === "string" ? body.token : "";
  if (!token) {
    throw rpcError("Unexpected response from the indexer API: missing token.");
  }
  return token;
}

async function saveTokenFile(path: string, token: string): Promise<void> {
  await mkdir(dirname(path), { recursive: true, mode: 0o700 });
  await writeFile(path, `${token}\n`, { mode: 0o600 });
  // writeFile's mode only applies at creation; chmod also tightens a
  // pre-existing file left looser by an earlier version.
  await chmod(path, 0o600);
}

/**
 * Runs the SEP-10 style login against the indexer: derives the address from
 * the secret key, fetches `GET /auth`, validates and signs the challenge
 * locally, exchanges it at `POST /auth` for a JWT, then prints or saves the
 * token.
 *
 * @throws {CliError} With documented exit codes for usage, auth, and API
 *   failures.
 */
export async function authLogin(
  options: AuthLoginOptions = {},
  dependencies: AuthLoginDependencies = {},
): Promise<AuthLoginResult> {
  const { secretKey } = resolveSecretKey(options);
  const apiUrl = resolveApiUrl(options.apiUrl);
  const doFetch = dependencies.fetch ?? fetch;
  const deriveAddress = dependencies.deriveAddress ?? defaultDeriveAddress;
  const verifyChallenge =
    dependencies.verifyChallenge ?? defaultVerifyChallenge;
  const signChallenge = dependencies.signChallenge ?? defaultSignChallenge;

  const address = await deriveAddress(secretKey);

  const challengePayload = await requestJson(
    `${apiUrl}/auth?address=${encodeURIComponent(address)}`,
    { method: "GET", headers: { Accept: "application/json" } },
    apiUrl,
    doFetch,
  );
  const challenge = parseChallenge(challengePayload);
  await verifyChallenge(challenge, address);
  const signedTransaction = await signChallenge(
    challenge.transaction,
    challenge.networkPassphrase,
    secretKey,
  );

  const tokenPayload = await requestJson(
    `${apiUrl}/auth`,
    {
      method: "POST",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
      },
      body: JSON.stringify({ transaction: signedTransaction }),
    },
    apiUrl,
    doFetch,
  );
  const token = parseToken(tokenPayload);

  let savedTo: string | undefined;
  if (options.output?.trim()) {
    savedTo = options.output.trim();
    try {
      await saveTokenFile(savedTo, token);
    } catch {
      throw rpcError(`Failed to write the API token to "${savedTo}".`);
    }
  }

  return { token, apiUrl, savedTo };
}

/**
 * Registers `trusttrove auth login`.
 *
 * On success the JWT is printed to stdout (or saved with `--output`, file
 * mode 0600). Failures are reported on stderr with a documented exit code.
 */
export function registerAuthLoginCommand(program: Command): Command {
  return getOrCreateCommandGroup(program, "auth", "Authentication commands")
    .command("login")
    .description(
      "Sign the indexer auth challenge with a secret key and print or save a JWT",
    )
    .option(
      "--secret-key-env <var>",
      `environment variable holding the Stellar secret key (default ${DEFAULT_SECRET_KEY_ENV_VAR})`,
    )
    .option(
      "--secret-key-file <path>",
      "file holding the Stellar secret key (read instead of any environment variable)",
    )
    .option(
      "--api-url <url>",
      `indexer API base URL (or set ${API_URL_ENV_VAR}; default ${DEFAULT_API_URL})`,
    )
    .option(
      "--output <file>",
      "write the JWT to this file with 0600 permissions instead of stdout",
    )
    .option("--json", "print the result as JSON and emit errors as JSON")
    .action(async (options: AuthLoginOptions) => {
      try {
        const { token, savedTo } = await authLogin(options);
        if (options.json) {
          console.log(JSON.stringify({ token, savedTo }, null, 2));
          return;
        }
        if (savedTo) {
          console.log(`Saved API token to ${savedTo} (mode 0600).`);
          return;
        }
        console.log(token);
        console.error(
          "Use this token with --token <jwt> or export TRUSTTROVE_API_TOKEN.",
        );
      } catch (error) {
        reportError(error, { json: options.json });
      }
    });
}
