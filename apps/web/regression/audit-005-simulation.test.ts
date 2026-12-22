import { createElement, type ChangeEvent } from "react";
import { screen, fireEvent, waitFor, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { InvoiceForm } from "../components/invoice/InvoiceForm";
import { renderWithProviders } from "@/test-utils/renderWithProviders";
import { InvoiceClient } from "@trusttrove/sdk";
import { useWalletStore } from "@/store/wallet";

const {
  simulateTransactionMock,
  listForFinancingMock,
  getMaxInvoiceLifetimeMock,
} = vi.hoisted(() => ({
  simulateTransactionMock: vi.fn(),
  listForFinancingMock: vi.fn(),
  getMaxInvoiceLifetimeMock: vi.fn(),
}));

vi.mock("@trusttrove/sdk", () => ({
  configureSDK: vi.fn(),
  InvoiceClient: vi.fn(function () {
    return {
      simulateTransaction: simulateTransactionMock,
      listForFinancing: listForFinancingMock,
      getMaxInvoiceLifetime: getMaxInvoiceLifetimeMock,
    };
  }),
  PoolClient: vi.fn(function () {}),
}));

vi.mock("@stellar/stellar-sdk", () => ({
  StrKey: {
    isValidEd25519PublicKey: vi.fn(
      (value: string) => typeof value === "string" && value.startsWith("G"),
    ),
  },
  xdr: { ScVal: { scvBytes: vi.fn((value) => value) } },
  nativeToScVal: vi.fn((value) => value),
}));

// Mock DatePicker with a plain date input so the test fills the form directly.
vi.mock("@/components/ui/date-picker", () => ({
  DatePicker: ({
    value,
    onChange,
    id,
  }: {
    value?: string;
    onChange: (value: string) => void;
    id?: string;
  }) =>
    createElement("input", {
      type: "date",
      id,
      "data-testid": "date-picker",
      value: value || "",
      onChange: (e: ChangeEvent<HTMLInputElement>) => onChange(e.target.value),
    }),
}));

const fetchMock = vi.fn();
global.fetch = fetchMock;

const INVOICE_ID = "a".repeat(64);
const WALLET_ADDRESS =
  "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF";

function localDate(daysFromToday: number): string {
  const date = new Date();
  date.setDate(date.getDate() + daysFromToday);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

async function fillAndReview() {
  fireEvent.change(screen.getByPlaceholderText(/stellar public key/i), {
    target: { value: WALLET_ADDRESS },
  });
  fireEvent.change(screen.getByPlaceholderText(/50,000\.00/i), {
    target: { value: "1000" },
  });
  fireEvent.change(screen.getByTestId("date-picker"), {
    target: { value: localDate(10) },
  });
  fireEvent.change(screen.getByPlaceholderText(/sha-256 document hash/i), {
    target: { value: "abc123hash" },
  });
  await act(async () => {
    fireEvent.click(
      screen.getByRole("button", { name: /review financing terms/i }),
    );
  });
}

describe("Regression: InvoiceForm listing simulation path (audit-005)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    fetchMock.mockReset();
    simulateTransactionMock.mockResolvedValue({
      success: true,
      functionName: "list_for_financing",
    });
    listForFinancingMock.mockResolvedValue(true);
    getMaxInvoiceLifetimeMock.mockResolvedValue(3650 * 86_400);
    useWalletStore.getState().disconnect();
    useWalletStore.getState().connect(WALLET_ADDRESS, "testnet");

    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (String(url).endsWith("/invoices") && init?.method === "POST") {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            invoice_id: INVOICE_ID,
            transaction_hash: "0xabcdef1234567890",
            status: "Created",
          }),
        };
      }
      if (String(url).endsWith("/invoices")) {
        return {
          ok: true,
          status: 200,
          json: async () => ({ data: [], total: 0, page: 1, limit: 20 }),
        };
      }
      if (String(url).includes(`/invoices/${INVOICE_ID}/status`)) {
        return {
          ok: true,
          status: 200,
          json: async () => ({ id: INVOICE_ID, status: "Cancelled" }),
        };
      }
      return { ok: false, status: 404, json: async () => ({}) };
    });
  });

  it("simulates list_for_financing before listing an invoice created with immediate listing", async () => {
    renderWithProviders(createElement(InvoiceForm));
    await fillAndReview();

    await act(async () => {
      fireEvent.click(screen.getByTestId("create-invoice-submit"));
    });

    await waitFor(() => {
      expect(simulateTransactionMock).toHaveBeenCalledWith(
        "list_for_financing",
        expect.any(Array),
        WALLET_ADDRESS,
      );
    });
    expect(InvoiceClient).toHaveBeenCalled();
    expect(simulateTransactionMock.mock.calls[0][1]).toHaveLength(2);
    expect(listForFinancingMock).toHaveBeenCalledWith(
      INVOICE_ID,
      200,
      WALLET_ADDRESS,
    );
  });

  it("shows a simulation error and does not list when simulateTransaction fails", async () => {
    simulateTransactionMock.mockRejectedValue(new Error("simulation reverted"));

    renderWithProviders(createElement(InvoiceForm));
    await fillAndReview();

    await act(async () => {
      fireEvent.click(screen.getByTestId("create-invoice-submit"));
    });

    await waitFor(() => {
      expect(
        screen.getAllByText(/simulation failed: simulation reverted/i).length,
      ).toBeGreaterThan(0);
    });
    expect(simulateTransactionMock).toHaveBeenCalledWith(
      "list_for_financing",
      expect.any(Array),
      WALLET_ADDRESS,
    );
    expect(listForFinancingMock).not.toHaveBeenCalled();
  });
});
