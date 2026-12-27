import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Command } from "commander";

import {
  fetchInvoiceEvents,
  formatInvoiceEventsTable,
  formatLedgerClosedAt,
  registerInvoiceEventsCommand,
} from "../src/commands/invoice-events.js";
import type { InvoiceEventRow } from "../src/commands/invoice-events.js";

const INVOICE_ID = "b2".repeat(32);
const API_URL = "http://localhost:8080";

const event: InvoiceEventRow = {
  id: 9,
  event_id: "0021255638529081344-0000000001",
  tx_hash: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
  contract_id: "CA4O3MR7LWHRSUDBNU6FY6UDFFYBN7TGBZXBDZB4OYYXFYXIFJ6RJF6B",
  ledger: 123456,
  ledger_closed_at: 1_735_689_600,
  event_type: "invoice_created",
  data: { invoice_id: INVOICE_ID },
};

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

async function runCli(args: string[]) {
  const program = new Command();
  registerInvoiceEventsCommand(program);
  await program.parseAsync([
    "node",
    "trusttrove",
    "invoice",
    "events",
    ...args,
  ]);
}

describe("invoice events command", () => {
  let fetchMock: ReturnType<typeof vi.fn>;
  let logSpy: ReturnType<typeof vi.spyOn>;
  let errorSpy: ReturnType<typeof vi.spyOn>;
  let originalExitCode: typeof process.exitCode;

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
    delete process.env.TRUSTTROVE_API_URL;
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    process.exitCode = originalExitCode;
  });

  it("prints the timeline as a table", async () => {
    fetchMock.mockResolvedValue(jsonResponse([event]));

    await runCli([INVOICE_ID, "--api-url", `${API_URL}/`]);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url] = fetchMock.mock.calls[0] as [string];
    expect(url).toBe(`${API_URL}/invoices/${INVOICE_ID}/events`);

    const output = stdout();
    expect(output).toContain("invoice_created");
    expect(output).toContain(String(event.ledger));
    expect(output).toContain(event.tx_hash as string);
    expect(process.exitCode).toBeUndefined();
  });

  it("prints the raw events as JSON with --json", async () => {
    fetchMock.mockResolvedValue(jsonResponse([event]));

    await runCli([INVOICE_ID, "--json"]);

    const payload = JSON.parse(stdout()) as InvoiceEventRow[];
    expect(payload).toHaveLength(1);
    expect(payload[0].event_type).toBe("invoice_created");
    expect(payload[0].data).toEqual({ invoice_id: INVOICE_ID });
  });

  it("handles an empty timeline", async () => {
    fetchMock.mockResolvedValue(jsonResponse([]));

    await runCli([INVOICE_ID]);

    expect(stdout()).toContain("No events found.");
    expect(process.exitCode).toBeUndefined();
  });

  it("reports a missing invoice as a usage error with a non-zero exit", async () => {
    fetchMock.mockResolvedValue(textResponse("invoice not found", 404));

    await runCli([INVOICE_ID]);

    expect(stderr()).toContain(`Invoice ${INVOICE_ID} was not found.`);
    expect(process.exitCode).toBe(1);
  });

  it("rejects a non-array response body", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(jsonResponse({ events: [] })),
    );

    await expect(fetchInvoiceEvents({ id: INVOICE_ID })).rejects.toThrow(
      "expected an events array",
    );
  });
});

describe("formatLedgerClosedAt", () => {
  it("renders a Unix-seconds close time and an em dash when absent", () => {
    expect(formatLedgerClosedAt(1_735_689_600)).toBe("2025-01-01T00:00:00Z");
    expect(formatLedgerClosedAt(0)).toBe("—");
    expect(formatLedgerClosedAt(undefined)).toBe("—");
  });

  it("renders a table with one row per event", () => {
    const table = formatInvoiceEventsTable([event, { ...event, id: 10 }]);
    expect(table).toContain("invoice_created");
    expect(table.split("\n")).toHaveLength(4); // header, rule, two rows
  });
});
