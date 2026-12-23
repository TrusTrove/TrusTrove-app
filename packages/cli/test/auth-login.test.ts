import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  chmodSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Command } from "commander";

// The command's default derive/verify/sign helpers import
// @stellar/stellar-sdk lazily; mocking the module keeps the runCli tests
// hermetic while still exercising the real default code paths (challenge
// validation and local signing) rather than stubbing them out.
const CHALLENGE_TX_DOUBLE = vi.hoisted(() => ({
  sign: vi.fn(),
  toXDR: vi.fn(() => "AAAA-signed-xdr"),
  operations: [
    {
      type: "manageData",
      name: "trusttrove auth",
      sourceAccount: "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB",
    },
  ],
  timeBounds: {
    minTime: 0,
    maxTime: Math.floor(Date.now() / 1000) + 600,
  },
}));

vi.mock("@stellar/stellar-sdk", () => ({
  Keypair: {
    fromSecret: vi.fn(() => ({
      publicKey: () =>
        "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB",
    })),
  },
  TransactionBuilder: {
    fromXDR: vi.fn(() => CHALLENGE_TX_DOUBLE),
  },
}));

import {
  authLogin,
  registerAuthLoginCommand,
} from "../src/commands/auth-login.js";

const ADDRESS = "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB";
const SECRET_KEY = "SSECRETKEYPLACEHOLDERPLACEHOLDERPLACEHOLDERPLACEHOLDER";
const TOKEN = "jwt-token";
const CHALLENGE_XDR = "AAAA-challenge-xdr";
const SIGNED_XDR = "AAAA-signed-xdr";

function jsonResponse(payload: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => payload,
    text: async () => "",
  } as Response;
}

function textResponse(body: string, status: number): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => ({}),
    text: async () => body,
  } as Response;
}

/** Deps that stub the stellar-sdk-backed signing helpers. */
const stubDeps = (signed: string = SIGNED_XDR) => ({
  deriveAddress: vi.fn().mockResolvedValue(ADDRESS),
  verifyChallenge: vi.fn().mockResolvedValue(undefined),
  signChallenge: vi.fn().mockResolvedValue(signed),
});

async function runCli(args: string[]) {
  const program = new Command();
  registerAuthLoginCommand(program);
  await program.parseAsync(["node", "trusttrove", "auth", "login", ...args]);
}

describe("auth login command", () => {
  let fetchMock: ReturnType<typeof vi.fn>;
  let logSpy: ReturnType<typeof vi.spyOn>;
  let errorSpy: ReturnType<typeof vi.spyOn>;
  let originalExitCode: typeof process.exitCode;
  let originalSecretEnv: string | undefined;
  let originalCustomEnv: string | undefined;

  const stdout = () =>
    logSpy.mock.calls.map((call) => String(call[0])).join("\n");
  const stderr = () =>
    errorSpy.mock.calls.map((call) => String(call[0])).join("\n");

  beforeEach(() => {
    fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);

    logSpy = vi.spyOn(console, "log").mockImplementation(() => {});
    errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});

    originalExitCode = process.exitCode;
    process.exitCode = undefined;
    originalSecretEnv = process.env.TRUSTTROVE_SECRET_KEY;
    originalCustomEnv = process.env.TRUSTTROVE_API_TOKEN;
    delete process.env.TRUSTTROVE_SECRET_KEY;
    delete process.env.TRUSTTROVE_API_TOKEN;
    delete process.env.TRUSTTROVE_API_URL;
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    process.exitCode = originalExitCode;

    if (originalSecretEnv === undefined)
      delete process.env.TRUSTTROVE_SECRET_KEY;
    else process.env.TRUSTTROVE_SECRET_KEY = originalSecretEnv;
    if (originalCustomEnv === undefined)
      delete process.env.TRUSTTROVE_API_TOKEN;
    else process.env.TRUSTTROVE_API_TOKEN = originalCustomEnv;
  });

  it("signs the fetched challenge and prints the minted token", async () => {
    process.env.TRUSTTROVE_SECRET_KEY = SECRET_KEY;
    fetchMock
      .mockResolvedValueOnce(
        jsonResponse({
          transaction: CHALLENGE_XDR,
          network_passphrase: "Test SDF Network ; September 2015",
        }),
      )
      .mockResolvedValueOnce(jsonResponse({ token: TOKEN }));
    const deps = stubDeps();

    // Drive the flow through the injected dependency stubs so their call
    // assertions are meaningful; the runCli reporting path is covered by the
    // --json and error tests below.
    const result = await authLogin({}, deps);

    expect(fetchMock).toHaveBeenCalledTimes(2);
    const [getUrl, getInit] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(getUrl).toBe(`http://localhost:8080/auth?address=${ADDRESS}`);
    expect(getInit.method).toBe("GET");
    const [postUrl, postInit] = fetchMock.mock.calls[1] as [
      string,
      RequestInit,
    ];
    expect(postUrl).toBe("http://localhost:8080/auth");
    expect(JSON.parse(String(postInit.body))).toEqual({
      transaction: SIGNED_XDR,
    });

    expect(depsAs(deps).deriveAddress).toHaveBeenCalledWith(SECRET_KEY);
    expect(depsAs(deps).verifyChallenge).toHaveBeenCalled();
    expect(depsAs(deps).signChallenge).toHaveBeenCalledWith(
      CHALLENGE_XDR,
      "Test SDF Network ; September 2015",
      SECRET_KEY,
    );

    expect(result.token).toBe(TOKEN);
    expect(result.apiUrl).toBe("http://localhost:8080");
  });

  it("reads the secret key from a named environment variable", async () => {
    process.env.MY_CLI_KEY = SECRET_KEY;
    fetchMock
      .mockResolvedValueOnce(
        jsonResponse({
          transaction: CHALLENGE_XDR,
          network_passphrase: "Test SDF Network ; September 2015",
        }),
      )
      .mockResolvedValueOnce(jsonResponse({ token: TOKEN }));

    await authLogin({ secretKeyEnv: "MY_CLI_KEY" }, stubDeps());

    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("reads the secret key from a file when requested", async () => {
    const dir = mkdtempSync(join(tmpdir(), "trusttrove-auth-"));
    const keyFile = join(dir, "secret");
    writeFileSync(keyFile, `${SECRET_KEY}\n`);

    fetchMock
      .mockResolvedValueOnce(
        jsonResponse({
          transaction: CHALLENGE_XDR,
          network_passphrase: "Test SDF Network ; September 2015",
        }),
      )
      .mockResolvedValueOnce(jsonResponse({ token: TOKEN }));
    const deps = stubDeps();

    const result = await authLogin({ secretKeyFile: keyFile }, deps);

    expect(result.token).toBe(TOKEN);
    expect(depsAs(deps).deriveAddress).toHaveBeenCalledWith(SECRET_KEY);
  });

  it("fails as a usage error before any request when no secret key is configured", async () => {
    await runCli([]);

    expect(fetchMock).not.toHaveBeenCalled();
    expect(stderr()).toContain("TRUSTTROVE_SECRET_KEY");
    expect(process.exitCode).toBe(1);
  });

  it("saves the token to the output file with 0600 permissions", async () => {
    process.env.TRUSTTROVE_SECRET_KEY = SECRET_KEY;
    const dir = mkdtempSync(join(tmpdir(), "trusttrove-auth-"));
    const nestedDir = join(dir, "config");
    mkdirSync(nestedDir, { recursive: true });
    const nested = join(nestedDir, "token");
    writeFileSync(nested, "stale-contents\n");
    chmodSync(nested, 0o644);

    fetchMock
      .mockResolvedValueOnce(
        jsonResponse({
          transaction: CHALLENGE_XDR,
          network_passphrase: "Test SDF Network ; September 2015",
        }),
      )
      .mockResolvedValueOnce(jsonResponse({ token: TOKEN }));

    await runCli(["--output", nested]);

    expect(readFileSync(nested, "utf-8").trim()).toBe(TOKEN);
    if (process.platform !== "win32") {
      expect(statSync(nested).mode & 0o777).toBe(0o600);
    }
    expect(stdout()).toContain(`Saved API token to ${nested}`);
  });

  it("reports a rejected challenge verification as an auth error", async () => {
    process.env.TRUSTTROVE_SECRET_KEY = SECRET_KEY;
    fetchMock.mockResolvedValueOnce(
      jsonResponse({
        transaction: CHALLENGE_XDR,
        network_passphrase: "Test SDF Network ; September 2015",
      }),
    );

    // Corrupt the mocked challenge's ManageData name so the command's real
    // default verification rejects it before signing; restore it afterwards
    // so later tests see a well-formed double again.
    const operation = CHALLENGE_TX_DOUBLE.operations[0];
    const originalName = operation.name;
    operation.name = "not-the-trusttrove-auth-key";
    try {
      await runCli([]);
    } finally {
      operation.name = originalName;
    }

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(stderr()).toContain("rejected before signing");
    expect(process.exitCode).toBe(3);
  });

  it("reports a rejected token exchange as an auth error", async () => {
    process.env.TRUSTTROVE_SECRET_KEY = SECRET_KEY;
    fetchMock
      .mockResolvedValueOnce(
        jsonResponse({
          transaction: CHALLENGE_XDR,
          network_passphrase: "Test SDF Network ; September 2015",
        }),
      )
      .mockResolvedValueOnce(
        textResponse("challenge verification failed", 401),
      );

    await runCli([]);

    expect(stderr()).toContain("rejected the request (HTTP 401)");
    expect(process.exitCode).toBe(3);
  });

  it("prints JSON on success with --json", async () => {
    process.env.TRUSTTROVE_SECRET_KEY = SECRET_KEY;
    fetchMock
      .mockResolvedValueOnce(
        jsonResponse({
          transaction: CHALLENGE_XDR,
          network_passphrase: "Test SDF Network ; September 2015",
        }),
      )
      .mockResolvedValueOnce(jsonResponse({ token: TOKEN }));

    await runCli(["--json"]);

    const payload = JSON.parse(stdout()) as { token: string };
    expect(payload.token).toBe(TOKEN);
  });
});

/** Narrows the stub deps object for call assertions. */
function depsAs(deps: ReturnType<typeof stubDeps>) {
  return deps;
}
