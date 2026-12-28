import { screen, fireEvent, waitFor, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { InvoiceForm } from "./InvoiceForm";
import { renderWithProviders } from "@/test-utils/renderWithProviders";
import { InvoiceClient } from "@trusttrove/sdk";
import { useWalletStore } from "@/store/wallet";
import { signTransaction } from "@stellar/freighter-api";

vi.mock("@stellar/freighter-api", () => ({
  signTransaction: vi.fn().mockResolvedValue("signed-xdr"),
}));

// The supported-asset picker is backed by a react-query contract read; the
// form tests exercise option handling with a deterministic list instead of a
// Soroban RPC round trip. The contract-address-valued entry also lets the
// create-path test assert that a contract-picked asset reaches POST /invoices.
vi.mock("@/hooks/useSupportedAssets", () => ({
  useSupportedAssets: () => ({
    options: [
      {
        value: "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS",
        label: "USDC",
        code: "USDC",
      },
      { value: "XLM", label: "XLM", code: "XLM" },
    ],
    isLoading: false,
    isFallback: false,
  }),
}));

vi.mock("@trusttrove/sdk", () => ({
  configureSDK: vi.fn(),
  InvoiceClient: vi.fn(function () {
    return { simulateTransaction: vi.fn().mockResolvedValue({}) };
  }),
  PoolClient: vi.fn(function () {}),
}));

vi.mock("@stellar/freighter-api", () => ({
  signTransaction: vi.fn().mockResolvedValue("signed-xdr"),
}));

vi.mock("@stellar/stellar-sdk", () => ({
  StrKey: {
    isValidEd25519PublicKey: vi.fn(
      (value: string) => typeof value === "string" && value.startsWith("G"),
    ),
  },
  xdr: { ScVal: { scvBytes: vi.fn() } },
  nativeToScVal: vi.fn(),
}));

// Mock DatePicker to simplify testing. It forwards the same id/aria wiring the
// real trigger receives so the labelled-field assertions below exercise it.
vi.mock("@/components/ui/date-picker", () => ({
  DatePicker: ({
    value,
    onChange,
    id,
    "aria-describedby": ariaDescribedBy,
  }: {
    value?: string;
    onChange: (value: string) => void;
    id?: string;
    "aria-describedby"?: string;
  }) => (
    <input
      type="date"
      id={id}
      aria-describedby={ariaDescribedBy}
      data-testid="date-picker"
      value={value || ""}
      onChange={(e) => onChange(e.target.value)}
    />
  ),
}));

// Global mock for fetch to spy on endpoint requests
const fetchMock = vi.fn();
global.fetch = fetchMock;

describe("InvoiceForm Component Boundary Tests", () => {
  beforeEach(() => {
    fetchMock.mockReset();
    vi.mocked(signTransaction).mockResolvedValue("signed-xdr");
  });

  it("renders the invoice form with labelled fields and submit button", () => {
    renderWithProviders(<InvoiceForm />);

    // Each of these controls is named by its <label>, not by a placeholder
    // (#998).
    expect(screen.getByLabelText(/buyer wallet address/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/^asset$/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/^due date$/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/^due date$/i)).toHaveAccessibleDescription(
      /select invoice maturity date/i,
    );
    expect(screen.getByLabelText(/document fingerprints/i)).toBeInTheDocument();
    expect(screen.getByText(/face value/i)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /review financing terms/i }),
    ).toBeInTheDocument();
  });

  it("shows review step with buyer address, face value, asset, due date, and document fingerprints, and preserves data on back edit", async () => {
    renderWithProviders(<InvoiceForm />);

    const buyerInput = screen.getByPlaceholderText(/stellar public key/i);
    fireEvent.change(buyerInput, {
      target: {
        value: "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
      },
    });

    const dateInput = screen.getByTestId("date-picker") as HTMLInputElement;
    const tomorrow = new Date();
    tomorrow.setDate(tomorrow.getDate() + 10);
    const dateStr = tomorrow.toISOString().split("T")[0];
    fireEvent.change(dateInput, {
      target: { value: dateStr },
    });

    const faceValueInput = screen.getByPlaceholderText(/50,000\.00/i);
    fireEvent.change(faceValueInput, { target: { value: "2500" } });

    const fpInput = screen.getByPlaceholderText(/sha-256 document hash/i);
    fireEvent.change(fpInput, { target: { value: "abc123hash" } });

    fireEvent.click(
      screen.getByRole("button", { name: /review financing terms/i }),
    );

    await waitFor(() => {
      expect(
        screen.getByText(
          /GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF/i,
        ),
      ).toBeInTheDocument();
      expect(screen.getAllByText(/2,500/i).length).toBeGreaterThan(0);
      expect(screen.getAllByText(/USDC/i).length).toBeGreaterThan(0);
      expect(screen.getByText(dateStr)).toBeInTheDocument();
      expect(screen.getByText(/abc123hash/i)).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: /back to edit|edit terms/i }),
    );

    expect((buyerInput as HTMLInputElement).value).toBe(
      "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
    );
    expect((faceValueInput as HTMLInputElement).value).toBe("2500");
    expect((fpInput as HTMLInputElement).value).toBe("abc123hash");
  });

  it("shows error for invalid buyer address on next step", async () => {
    renderWithProviders(<InvoiceForm />);

    // Enter invalid buyer address
    const buyerInput = screen.getByPlaceholderText(/stellar public key/i);
    fireEvent.change(buyerInput, { target: { value: "invalid-address" } });

    // Fill a valid future due date so the only failure is buyer validation
    const dateInput = screen.getByTestId("date-picker") as HTMLInputElement;
    const tomorrow = new Date();
    tomorrow.setDate(tomorrow.getDate() + 1);
    fireEvent.change(dateInput, {
      target: { value: tomorrow.toISOString().split("T")[0] },
    });

    const faceValueInput = screen.getByPlaceholderText(/50,000\.00/i);
    fireEvent.change(faceValueInput, { target: { value: "1500" } });

    const fpInput = screen.getByPlaceholderText(/sha-256 document hash/i);
    fireEvent.change(fpInput, { target: { value: "abc123hash" } });

    // Click the next step button
    fireEvent.click(
      screen.getByRole("button", { name: /review financing terms/i }),
    );

    // Should show validation error for buyer address
    await waitFor(() => {
      expect(
        screen.getAllByText(/valid stellar public key/i).length,
      ).toBeGreaterThan(0);
    });
  });

  it("announces the inline submission error via role=alert (#1106)", async () => {
    renderWithProviders(<InvoiceForm />);

    const buyerInput = screen.getByPlaceholderText(/stellar public key/i);
    fireEvent.change(buyerInput, { target: { value: "invalid-address" } });

    const dateInput = screen.getByTestId("date-picker") as HTMLInputElement;
    const tomorrow = new Date();
    tomorrow.setDate(tomorrow.getDate() + 1);
    fireEvent.change(dateInput, {
      target: { value: tomorrow.toISOString().split("T")[0] },
    });

    fireEvent.change(screen.getByPlaceholderText(/50,000\.00/i), {
      target: { value: "1500" },
    });
    fireEvent.change(screen.getByPlaceholderText(/sha-256 document hash/i), {
      target: { value: "abc123hash" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: /review financing terms/i }),
    );

    const alerts = await screen.findAllByRole("alert");
    expect(alerts[0]).toHaveTextContent(/valid stellar public key/i);
  });

  it("rejects a due date less than 7 days from today", async () => {
    renderWithProviders(<InvoiceForm />);

    // Enter a valid buyer address
    const buyerInput = screen.getByPlaceholderText(/stellar public key/i);
    fireEvent.change(buyerInput, {
      target: {
        value: "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
      },
    });

    // Fill a valid face value
    const faceValueInput = screen.getByPlaceholderText(/50,000\.00/i);
    fireEvent.change(faceValueInput, { target: { value: "1500" } });

    fireEvent.change(screen.getByPlaceholderText(/sha-256 document hash/i), {
      target: { value: "abc123hash" },
    });

    // Set due date to 3 days from today (below the 7-day minimum)
    const dateInput = screen.getByTestId("date-picker") as HTMLInputElement;
    const threeDays = new Date();
    threeDays.setDate(threeDays.getDate() + 3);
    fireEvent.change(dateInput, {
      target: { value: threeDays.toISOString().split("T")[0] },
    });

    fireEvent.click(
      screen.getByRole("button", { name: /review financing terms/i }),
    );

    await waitFor(() => {
      expect(
        screen.getAllByText(/at least 7 days from today/i).length,
      ).toBeGreaterThan(0);
    });
  });

  it("rejects a due date more than 365 days from today", async () => {
    renderWithProviders(<InvoiceForm />);

    // Enter a valid buyer address
    const buyerInput = screen.getByPlaceholderText(/stellar public key/i);
    fireEvent.change(buyerInput, {
      target: {
        value: "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
      },
    });

    // Fill a valid face value
    const faceValueInput = screen.getByPlaceholderText(/50,000\.00/i);
    fireEvent.change(faceValueInput, { target: { value: "1500" } });

    fireEvent.change(screen.getByPlaceholderText(/sha-256 document hash/i), {
      target: { value: "abc123hash" },
    });

    // Set due date to 400 days from today (above the 365-day maximum)
    const dateInput = screen.getByTestId("date-picker") as HTMLInputElement;
    const fourHundredDays = new Date();
    fourHundredDays.setDate(fourHundredDays.getDate() + 400);
    fireEvent.change(dateInput, {
      target: { value: fourHundredDays.toISOString().split("T")[0] },
    });

    fireEvent.click(
      screen.getByRole("button", { name: /review financing terms/i }),
    );

    await waitFor(() => {
      expect(
        screen.getAllByText(/within 365 days from today/i).length,
      ).toBeGreaterThan(0);
    });
  });

  // #1097: when createInvoice succeeds but the immediate listing fails, the
  // compensating rollback must PATCH /invoices/:id/status to mark the invoice
  // Cancelled instead of leaving it "pending listing" forever.
  it("cancels the created invoice when listing fails and produces no 404", async () => {
    act(() => {
      useWalletStore.getState().connect("G123", "testnet");
    });

    // Simulation succeeds, but listing (listForFinancing) fails.
    vi.mocked(InvoiceClient).mockImplementation(function () {
      return {
        simulateTransaction: vi.fn().mockResolvedValue({}),
        listForFinancing: vi
          .fn()
          .mockRejectedValue(new Error("listing failed")),
      };
    } as any);

    const invoiceId = "inv-123";
    const patchCalls: Array<{ url: string; init?: RequestInit }> = [];
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      patchCalls.push({ url, init });
      if (String(url).endsWith("/invoices") && init?.method === "POST") {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            invoice_id: invoiceId,
            transaction: "unsigned-xdr",
            network_passphrase: "Test SDF Network ; September 2015",
          }),
        };
      }
      if (String(url).endsWith("/invoices/submit") && init?.method === "POST") {
        return {
          ok: true,
          status: 201,
          json: async () => ({
            invoice_id: invoiceId,
            transaction_hash: "0xabcdef1234567890",
            status: "Created",
          }),
        };
      }
      if (String(url).includes(`/invoices/${invoiceId}/status`)) {
        return {
          ok: true,
          status: 200,
          json: async () => ({ id: invoiceId, status: "Cancelled" }),
        };
      }
      return { ok: false, status: 404, json: async () => ({}) };
    });

    renderWithProviders(<InvoiceForm />);

    // Step 1: fill the form and move to step 2.
    await act(async () => {
      const buyerInput = screen.getByPlaceholderText(/stellar public key/i);
      fireEvent.change(buyerInput, {
        target: {
          value: "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
        },
      });
      const faceValueInput = screen.getByPlaceholderText(/50,000\.00/i);
      fireEvent.change(faceValueInput, { target: { value: "1500" } });
      const fpInput = screen.getByPlaceholderText(/sha-256 document hash/i);
      fireEvent.change(fpInput, { target: { value: "abc123hash" } });
      const dateInput = screen.getByTestId("date-picker") as HTMLInputElement;
      const nextWeek = new Date();
      nextWeek.setDate(nextWeek.getDate() + 8);
      fireEvent.change(dateInput, {
        target: { value: nextWeek.toISOString().split("T")[0] },
      });
      fireEvent.click(
        screen.getByRole("button", { name: /review financing terms/i }),
      );
    });

    // Step 2: trigger creation (immediate list is on by default).
    await act(async () => {
      fireEvent.click(screen.getByTestId("create-invoice-submit"));
    });

    // The rollback must call PATCH /invoices/:id/status (not a 404ing path).
    await waitFor(() => {
      expect(
        patchCalls.some(
          (c) =>
            String(c.url).includes(`/invoices/${invoiceId}/status`) &&
            c.init?.method === "PATCH",
        ),
      ).toBe(true);
    });

    const patchCall = patchCalls.find((c) =>
      String(c.url).includes(`/invoices/${invoiceId}/status`),
    );
    expect(patchCall).toBeDefined();
    expect(patchCall!.init!.method).toBe("PATCH");
    expect(JSON.parse(String(patchCall!.init!.body))).toEqual({
      status: "Cancelled",
    });

    // No 404 path was hit for the cleanup.
    expect(
      patchCalls.some((c) => String(c.url).includes("/api/invoices")),
    ).toBe(false);

    await waitFor(() => {
      expect(screen.getAllByText(/cancelled/i).length).toBeGreaterThan(0);
    });
  });

  // #1490: the picker's contract-backed entry must reach POST /invoices as
  // the funding asset, so creation uses the SAC contract address the pool
  // contract reported rather than a hardcoded asset code.
  it("sends the chosen funding asset's contract address to the create call", async () => {
    const CONTRACT_ASSET =
      "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS";
    const createBodies: Array<Record<string, unknown>> = [];
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (String(url).endsWith("/invoices") && init?.method === "POST") {
        createBodies.push(
          JSON.parse(String(init.body)) as Record<string, unknown>,
        );
        return {
          ok: true,
          status: 200,
          json: async () => ({
            invoice_id: "inv-asset",
            transaction: "unsigned-xdr",
            network_passphrase: "Test SDF Network ; September 2015",
          }),
        };
      }
      if (String(url).endsWith("/invoices/submit") && init?.method === "POST") {
        return {
          ok: true,
          status: 201,
          json: async () => ({
            invoice_id: "inv-asset",
            transaction_hash: "0xhash",
            status: "Created",
          }),
        };
      }
      return { ok: false, status: 404, json: async () => ({}) };
    });

    renderWithProviders(<InvoiceForm />);

    const assetSelect = screen.getByLabelText(/^asset$/i) as HTMLSelectElement;
    fireEvent.change(assetSelect, { target: { value: CONTRACT_ASSET } });
    expect(assetSelect.value).toBe(CONTRACT_ASSET);

    const buyerInput = screen.getByPlaceholderText(/stellar public key/i);
    fireEvent.change(buyerInput, {
      target: {
        value: "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
      },
    });
    const faceValueInput = screen.getByPlaceholderText(/50,000\.00/i);
    fireEvent.change(faceValueInput, { target: { value: "1500" } });
    fireEvent.change(screen.getByPlaceholderText(/sha-256 document hash/i), {
      target: { value: "abc123hash" },
    });
    const dateInput = screen.getByTestId("date-picker") as HTMLInputElement;
    const nextWeek = new Date();
    nextWeek.setDate(nextWeek.getDate() + 10);
    fireEvent.change(dateInput, {
      target: { value: nextWeek.toISOString().split("T")[0] },
    });

    // Immediate listing needs a connected wallet; disable it so the test
    // exercises the create payload alone.
    fireEvent.click(
      screen.getByLabelText(/list for immediate lp financing at creation/i),
    );

    fireEvent.click(
      screen.getByRole("button", { name: /review financing terms/i }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("create-invoice-submit")).toBeInTheDocument();
    });
    fireEvent.click(screen.getByTestId("create-invoice-submit"));

    await waitFor(() => {
      expect(createBodies).toHaveLength(1);
    });
    expect(createBodies[0].funding_asset).toBe(CONTRACT_ASSET);
    expect(createBodies[0].buyer).toBe(
      "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
    );
  });
});
