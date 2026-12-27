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
import { formatTable } from "./list-invoices.js";
import { getOrCreateCommandGroup } from "./parents.js";

/** One indexed event as returned by `GET /invoices/{id}/events`. */
export interface InvoiceEventRow {
  id: number;
  event_id: string;
  tx_hash?: string | null;
  contract_id: string;
  ledger: number;
  ledger_closed_at: number;
  event_type: string;
  data?: unknown;
  invoice_issuer?: string;
}

export interface InvoiceEventsOptions {
  /** Invoice id (hex) whose event timeline should be listed. */
  id?: string;
  /** Indexer API base URL. */
  apiUrl?: string;
  /** Emit the events as JSON; also makes errors JSON. */
  json?: boolean;
}

export interface InvoiceEventsResult {
  events: InvoiceEventRow[];
  /** Redacted API base URL, for diagnostics. */
  apiUrl: string;
  table: string;
}

export interface InvoiceEventsDependencies {
  /** Overridable for tests; defaults to the global `fetch`. */
  fetch?: typeof fetch;
}

const TABLE_HEADERS = ["ID", "EVENT", "LEDGER", "CLOSED AT", "TX HASH"];

function resolveInvoiceId(options: InvoiceEventsOptions): string {
  const id = (options.id ?? "").trim();
  if (!id) {
    throw usageError("An invoice id is required. Pass: invoice events <id>.");
  }
  return id;
}

/** Renders an event's close timestamp (`ledger_closed_at`, Unix seconds). */
export function formatLedgerClosedAt(
  ledgerClosedAt: number | null | undefined,
): string {
  if (!ledgerClosedAt) return "—";
  return `${new Date(ledgerClosedAt * 1000).toISOString().slice(0, 19)}Z`;
}

/**
 * Renders the event timeline as a table, newest rows in API order. The raw
 * event payload is intentionally not printed in table mode; `--json` carries
 * it in full.
 */
export function formatInvoiceEventsTable(events: InvoiceEventRow[]): string {
  const rows = events.map((event) => [
    String(event.id),
    event.event_type,
    String(event.ledger),
    formatLedgerClosedAt(event.ledger_closed_at),
    event.tx_hash ?? "—",
  ]);
  return formatTable(TABLE_HEADERS, rows);
}

function parseEvents(payload: unknown): InvoiceEventRow[] {
  if (!Array.isArray(payload)) {
    throw rpcError(
      "Unexpected response from the indexer API: expected an events array.",
    );
  }
  return payload as InvoiceEventRow[];
}

async function fetchEventsById(
  apiUrl: string,
  id: string,
  doFetch: typeof fetch,
): Promise<InvoiceEventRow[]> {
  const url = `${apiUrl}/invoices/${encodeURIComponent(id)}/events`;
  let response: Response;
  try {
    response = await doFetch(url, {
      method: "GET",
      headers: { Accept: "application/json" },
    });
  } catch (error) {
    const message = error instanceof Error ? error.message : "unknown error";
    throw rpcError(
      `Failed to reach the indexer API at ${redactUrl(apiUrl)}: ${message}`,
    );
  }

  if (response.status === 404) {
    throw usageError(`Invoice ${id} was not found.`);
  }
  if (response.status === 401 || response.status === 403) {
    throw authError(
      `The indexer API rejected the request (HTTP ${response.status}). Invoice event reads are public and need no token.`,
    );
  }
  if (!response.ok) {
    const body = await response.text().catch(() => "");
    const detail = body.trim() ? `: ${redactUrls(body.trim())}` : "";
    throw rpcError(`The indexer API returned HTTP ${response.status}${detail}`);
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw rpcError("The indexer API returned invalid JSON.");
  }
  // The handler never emits null, but a defensive [] keeps a JSON "null"
  // body from crashing the table renderer.
  if (payload === null) return [];
  return parseEvents(payload);
}

/**
 * Fetches one invoice's event timeline from `GET /invoices/{id}/events` and
 * returns it with its table rendering.
 *
 * @throws {CliError} With {@link EXIT_USAGE} for a missing invoice (404) and
 *   documented codes for transport and auth failures.
 */
export async function fetchInvoiceEvents(
  options: InvoiceEventsOptions = {},
  dependencies: InvoiceEventsDependencies = {},
): Promise<InvoiceEventsResult> {
  const id = resolveInvoiceId(options);
  const apiUrl = resolveApiUrl(options.apiUrl);
  const doFetch = dependencies.fetch ?? fetch;
  const events = await fetchEventsById(apiUrl, id, doFetch);
  return { events, apiUrl, table: formatInvoiceEventsTable(events) };
}

/**
 * Registers `trusttrove invoice events <id>`.
 *
 * Output goes to stdout as a table, or as JSON with `--json`; a missing
 * invoice is a usage error with a non-zero exit code.
 */
export function registerInvoiceEventsCommand(program: Command): Command {
  return getOrCreateCommandGroup(program, "invoice", "Invoice commands")
    .command("events <id>")
    .description(
      "List the indexed event timeline for one invoice from the indexer",
    )
    .option(
      "--api-url <url>",
      `indexer API base URL (or set ${API_URL_ENV_VAR}; default ${DEFAULT_API_URL})`,
    )
    .option("--json", "print the events as JSON and emit errors as JSON")
    .action(async (id: string, options: InvoiceEventsOptions) => {
      try {
        const { events, table } = await fetchInvoiceEvents({
          ...options,
          id,
        });
        if (options.json) {
          console.log(JSON.stringify(events, null, 2));
          return;
        }
        if (events.length === 0) {
          console.log("No events found.");
          return;
        }
        console.log(table);
      } catch (error) {
        reportError(error, { json: options.json });
      }
    });
}
