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
import { formatDueDate, formatTable } from "./list-invoices.js";
import type { IndexerInvoice } from "./invoice-export.js";
import { getOrCreateCommandGroup } from "./parents.js";

export interface InvoiceGetOptions {
  /** Invoice id (hex) to inspect. */
  id?: string;
  /** Indexer API base URL. */
  apiUrl?: string;
  /** Emit the invoice as JSON; also makes errors JSON. */
  json?: boolean;
}

export interface InvoiceGetResult {
  invoice: IndexerInvoice;
  /** Redacted API base URL, for diagnostics. */
  apiUrl: string;
  /** Rendered FIELD/VALUE table for stdout. */
  table: string;
}

export interface InvoiceGetDependencies {
  /** Overridable for tests; defaults to the global `fetch`. */
  fetch?: typeof fetch;
}

function resolveInvoiceId(options: InvoiceGetOptions): string {
  const id = (options.id ?? "").trim();
  if (!id) {
    throw usageError("An invoice id is required. Pass: invoice get <id>.");
  }
  return id;
}

/** Optional timestamp rows appended to the detail table when present. */
function optionalDateRow(label: string, value: number | null | undefined) {
  if (value === null || value === undefined) return null;
  return [label, formatDueDate(value)] as [string, string];
}

/**
 * Renders one invoice as a FIELD/VALUE table. Amount columns keep the exact
 * decimal strings the indexer returned, so full-precision face values are
 * never lossily converted.
 */
export function formatInvoiceDetail(invoice: IndexerInvoice): string {
  const rows: string[][] = [
    ["ID", invoice.id],
    ["ISSUER", invoice.issuer],
    ["BUYER", invoice.buyer],
    ["FACE VALUE (STROOPS)", invoice.face_value],
    ["FUNDED (STROOPS)", invoice.funded_amount],
    ["DISCOUNT BPS", String(invoice.discount_bps)],
    ["STATUS", invoice.status],
    ["DUE DATE", formatDueDate(invoice.due_date)],
    ["CREATED AT", formatDueDate(invoice.created_at)],
  ];

  const optional = [
    optionalDateRow("FUNDED AT", invoice.funded_at),
    optionalDateRow("SHIPPED AT", invoice.shipped_at),
    optionalDateRow("REPAID AT", invoice.repaid_at),
  ];
  for (const row of optional) {
    if (row) rows.push(row);
  }

  return formatTable(["FIELD", "VALUE"], rows);
}

async function fetchInvoiceById(
  apiUrl: string,
  id: string,
  doFetch: typeof fetch,
): Promise<IndexerInvoice> {
  const url = `${apiUrl}/invoices/${encodeURIComponent(id)}`;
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
      `The indexer API rejected the request (HTTP ${response.status}). Invoice reads are public and need no token.`,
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

  const body =
    payload && typeof payload === "object"
      ? (payload as Record<string, unknown>)
      : {};
  if (typeof body.id !== "string" || !body.id) {
    throw rpcError(
      "Unexpected response from the indexer API: missing invoice id.",
    );
  }
  return payload as IndexerInvoice;
}

/**
 * Fetches a single invoice from `GET /invoices/{id}` and returns it with its
 * table rendering.
 *
 * @throws {CliError} With {@link EXIT_USAGE} for a missing invoice (404) and
 *   documented codes for transport and auth failures.
 */
export async function fetchInvoice(
  options: InvoiceGetOptions = {},
  dependencies: InvoiceGetDependencies = {},
): Promise<InvoiceGetResult> {
  const id = resolveInvoiceId(options);
  const apiUrl = resolveApiUrl(options.apiUrl);
  const doFetch = dependencies.fetch ?? fetch;
  const invoice = await fetchInvoiceById(apiUrl, id, doFetch);
  return { invoice, apiUrl, table: formatInvoiceDetail(invoice) };
}

/**
 * Registers `trusttrove invoice get <id>`.
 *
 * Output goes to stdout as a FIELD/VALUE table, or as JSON with `--json`;
 * a missing invoice is a usage error with a non-zero exit code.
 */
export function registerInvoiceGetCommand(program: Command): Command {
  return getOrCreateCommandGroup(program, "invoice", "Invoice commands")
    .command("get <id>")
    .description("Fetch and print one invoice from the indexer by its id")
    .option(
      "--api-url <url>",
      `indexer API base URL (or set ${API_URL_ENV_VAR}; default ${DEFAULT_API_URL})`,
    )
    .option("--json", "print the invoice as JSON and emit errors as JSON")
    .action(async (id: string, options: InvoiceGetOptions) => {
      try {
        const { invoice, table } = await fetchInvoice({ ...options, id });
        if (options.json) {
          console.log(JSON.stringify(invoice, null, 2));
          return;
        }
        console.log(table);
      } catch (error) {
        reportError(error, { json: options.json });
      }
    });
}
