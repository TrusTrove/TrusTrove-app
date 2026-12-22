import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Command } from "commander";

import {
  fetchInvoice,
  formatInvoiceDetail,
  registerInvoiceGetCommand,
} from "../src/commands/invoice-get.js";
import type { IndexerInvoice } from "../src/commands/invoice-export.js";

const INVOICE_ID = "a1".repeat(32);
const API_URL = "http://localhost:8080";

const invoice: IndexerInvoice = {
  id: INVOICE_ID,
  issuer: "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB",
  buyer: "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
  face_value: "1000000000000000000000000000000",
  discount_bps: 500,
  funded_amount: "900000000000000000000000000000",
  due_date: 1_735_689_600,
  status: "Funded",
  created_at: 1_735_430_400,
  funded_at: 1_735_500_000,
  shipped_at: null,
  repaid_at: null,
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
  registerInvoiceGetCommand(program);
  await program.parseAsync(["node", "trusttrove", "invoice", "get", ...args]);
}

describe("invoice get command", () => {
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

  it("prints the invoice as a field table", async () => {
    fetchMock.mockResolvedValue(jsonResponse(invoice));

    await runCli([INVOICE_ID, "--api-url", `${API_URL}/`]);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url] = fetchMock.mock.calls[0] as [string];
    expect(url).toBe(`${API_URL}/invoices/${INVOICE_ID}`);

    const output = stdout();
    expect(output).toContain("FIELD");
    expect(output).toContain(invoice.id);
    expect(output).toContain("Funded");
    // Amount precision survives: the raw decimal string is printed as-is.
    expect(output).toContain(invoice.face_value);
    expect(process.exitCode).toBeUndefined();
  });

  it("prints the invoice as JSON with --json", async () => {
    fetchMock.mockResolvedValue(jsonResponse(invoice));

    await runCli([INVOICE_ID, "--json"]);

    const payload = JSON.parse(stdout()) as IndexerInvoice;
    expect(payload.id).toBe(INVOICE_ID);
    expect(payload.status).toBe("Funded");
  });

  it("reports a missing invoice as a usage error with a non-zero exit", async () => {
    fetchMock.mockResolvedValue(textResponse("invoice not found", 404));

    await runCli([INVOICE_ID]);

    expect(stderr()).toContain(`Invoice ${INVOICE_ID} was not found.`);
    expect(process.exitCode).toBe(1);
  });

  it("redacts a provider key from a network failure message", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockRejectedValue(new Error("connect ECONNREFUSED")),
    );

    await expect(
      fetchInvoice({
        id: INVOICE_ID,
        apiUrl: "https://user:key@api.example.com",
      }),
    ).rejects.toThrow(
      "Failed to reach the indexer API at https://***@api.example.com",
    );
  });
});

describe("formatInvoiceDetail", () => {
  it("appends optional timestamp rows only when the API reported them", () => {
    const table = formatInvoiceDetail(invoice);
    expect(table).toContain("FUNDED AT");
    expect(table).not.toContain("SHIPPED AT");
    expect(table).not.toContain("REPAID AT");
  });
});
