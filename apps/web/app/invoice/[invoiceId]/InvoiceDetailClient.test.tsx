import React from "react";
import {
  render,
  screen,
  fireEvent,
  waitFor,
  within,
} from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import InvoiceDetailClient from "./InvoiceDetailClient";
import { useInvoice, useInvoiceActions } from "@/hooks/useInvoices";
import { useWalletStore } from "@/store/wallet";
import type { Invoice } from "@/types";
import { generateInvoicePdf } from "@/lib/invoicePdf";

// next/navigation's useRouter throws outside of an App Router provider.
vi.mock("next/navigation", () => ({
  useRouter: vi.fn(),
  usePathname: vi.fn(() => "/invoice/abc"),
}));

// Keep the page-level shell out of these tests so they exercise
// InvoiceDetailClient's own rendering and interactions in isolation.
vi.mock("@/components/shared/PageLayout", () => ({
  PageLayout: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/hooks/useInvoices", () => ({
  useInvoice: vi.fn(),
  useInvoiceActions: vi.fn(),
}));

vi.mock("@/store/wallet", () => ({
  useWalletStore: vi.fn(),
}));

// The confirmation dialog is rendered by the app shell, which is not present
// in these isolated component tests. Mock the confirm store so that requesting
// an action immediately invokes it (the same behavior as clicking CONFIRM).
vi.mock("@/store/confirmDialog", () => ({
  useConfirmDialogStore: vi.fn(() => ({
    request: vi.fn((action: { fn: () => void }) => action.fn()),
    cancel: vi.fn(),
    pendingAction: null,
  })),
}));

// The PDF export is exercised in lib/invoicePdf.test.ts; here it is only
// asserted that the button wiring calls it.
vi.mock("@/lib/invoicePdf", () => ({
  generateInvoicePdf: vi.fn(),
}));

const ISSUER = "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB";
const BUYER = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5";
const INVOICE_ID =
  "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2";

const nowSecs = Math.floor(Date.now() / 1000);

const makeInvoice = (overrides: Partial<Invoice> = {}): Invoice => ({
  id: INVOICE_ID,
  status: "Funded",
  issuer: ISSUER,
  buyer: BUYER,
  faceValue: 1_000_000_000n, // 100.00 USDC
  asset: "USDC",
  discountBps: 500,
  fundedAmount: 0n,
  dueDate: nowSecs + 30 * 24 * 3600,
  createdAt: nowSecs - 10 * 24 * 3600,
  fundedAt: nowSecs - 5 * 24 * 3600,
  shippedAt: null,
  issuerConfirmed: false,
  buyerConfirmed: false,
  repaidAt: null,
  ...overrides,
});

describe("InvoiceDetailClient", () => {
  let mockRefetch: ReturnType<typeof vi.fn>;
  let mockShipInvoice: ReturnType<typeof vi.fn>;
  let mockConfirmDelivery: ReturnType<typeof vi.fn>;
  let mockRepayInvoice: ReturnType<typeof vi.fn>;
  let mockDefaultInvoice: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.clearAllMocks();

    // jsdom has no IntersectionObserver; next/link relies on it.
    class IntersectionObserverMock {
      readonly root: Element | null = null;
      readonly rootMargin = "";
      readonly thresholds: ReadonlyArray<number> = [];
      observe = vi.fn();
      unobserve = vi.fn();
      disconnect = vi.fn();
      takeRecords = () => [];
    }
    (globalThis as any).IntersectionObserver = IntersectionObserverMock;

    Object.assign(navigator, {
      clipboard: {
        writeText: vi.fn().mockResolvedValue(undefined),
      },
    });

    mockRefetch = vi.fn().mockResolvedValue(undefined);
    mockShipInvoice = vi.fn().mockResolvedValue("ship-tx-hash");
    mockConfirmDelivery = vi.fn().mockResolvedValue("confirm-tx-hash");
    mockRepayInvoice = vi.fn().mockResolvedValue("repay-tx-hash");
    mockDefaultInvoice = vi.fn().mockResolvedValue("default-tx-hash");

    vi.mocked(useInvoice).mockReturnValue({
      invoice: makeInvoice(),
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);

    vi.mocked(useInvoiceActions).mockReturnValue({
      shipInvoice: mockShipInvoice,
      confirmDelivery: mockConfirmDelivery,
      repayInvoice: mockRepayInvoice,
      defaultInvoice: mockDefaultInvoice,
    } as any);

    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: null,
        connected: false,
        network: null,
        token: null,
        role: "issuer",
      };
      return selector ? selector(state) : state;
    }) as any);
  });

  // #1118: the server render hands over the invoice it already fetched.
  // Forwarding it as `initialData` is what removes the client's second
  // no-store round-trip; the raw JSON is re-parsed here because `faceValue`
  // and `fundedAmount` are BigInts and cannot cross the prop boundary.
  it("seeds the query from a server-fetched invoice", () => {
    render(
      <InvoiceDetailClient
        invoiceId={INVOICE_ID}
        initialInvoice={{
          id: INVOICE_ID,
          issuer: ISSUER,
          buyer: BUYER,
          face_value: "10000000000",
          asset: "USDC",
          discount_bps: 200,
          funded_amount: "8000000000",
          due_date: nowSecs + 86400,
          status: "Funded",
          created_at: nowSecs,
        }}
      />,
    );

    expect(vi.mocked(useInvoice)).toHaveBeenCalledWith(INVOICE_ID, {
      initialData: expect.objectContaining({
        id: INVOICE_ID,
        faceValue: 10000000000n,
      }),
    });
  });

  it("seeds nothing when the server had no invoice to hand over", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(vi.mocked(useInvoice)).toHaveBeenCalledWith(INVOICE_ID, {
      initialData: undefined,
    });
  });

  it("renders the loading state while the invoice is being fetched", () => {
    vi.mocked(useInvoice).mockReturnValue({
      invoice: undefined,
      isLoading: true,
      error: null,
      refetch: mockRefetch,
    } as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    // #990: the message must be a polite live region, not just visible text.
    const message = screen.getByText(
      /Fetching invoice state from ledger\.\.\./i,
    );
    expect(message).toBeInTheDocument();
    expect(message).toHaveAttribute("role", "status");
  });

  it("renders the not-found state and returns to the dashboard", () => {
    vi.mocked(useInvoice).mockReturnValue({
      invoice: undefined,
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(screen.getByText(/Ledger entry not found/i)).toBeInTheDocument();
    expect(screen.getByText(new RegExp(INVOICE_ID))).toBeInTheDocument();

    expect(
      screen.getByRole("link", { name: /Return to Dashboard/i }),
    ).toHaveAttribute("href", "/dashboard");
  });

  it("uses a breadcrumb landmark, a current-page item, and level-two section headings", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    const breadcrumb = screen.getByRole("navigation", {
      name: /breadcrumb/i,
    });
    const crumbs = within(breadcrumb).getAllByRole("link");
    expect(crumbs).toHaveLength(1);
    expect(crumbs[0]).toHaveAccessibleName(/Dashboard/i);
    expect(crumbs[0]).toHaveAttribute("href", "/dashboard");
    expect(within(breadcrumb).getByText(/Invoice #/i)).toHaveAttribute(
      "aria-current",
      "page",
    );

    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
    for (const name of [
      /Soroban Transaction Progress/i,
      /Expected vs\. Actual Settlement/i,
      /Obligation Parties/i,
      /Escrow Security Vault/i,
      /Maturity Parameters/i,
      /Share Invoice/i,
    ]) {
      expect(
        screen.getByRole("heading", { name, level: 2 }),
      ).toBeInTheDocument();
    }
  });

  it("renders document fingerprints when available and handles empty state safely", () => {
    const invoiceWithDocs = makeInvoice({
      documentHashes: [
        {
          name: "Commercial_Invoice.pdf",
          hash: "abc123hash",
          algorithm: "SHA-256",
        },
      ],
    } as any);

    vi.mocked(useInvoice).mockReturnValue({
      invoice: invoiceWithDocs,
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(screen.getByText("Commercial_Invoice.pdf")).toBeInTheDocument();
    expect(screen.getByText("abc123hash")).toBeInTheDocument();
    expect(screen.getByText("SHA-256")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Copy Commercial_Invoice.pdf hash/i }),
    ).toBeInTheDocument();
  });

  it("renders empty document fingerprint message gracefully when missing", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(
      screen.getByText(/No Recorded Document Hashes/i),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Copy.*hash/i }),
    ).not.toBeInTheDocument();
  });

  it("renders the full invoice detail view for a funded invoice", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(screen.getByText(/INVOICE AUDIT LEDGER/i)).toBeInTheDocument();
    expect(screen.getByText(INVOICE_ID)).toBeInTheDocument();
    expect(screen.getByText(ISSUER)).toBeInTheDocument();
    expect(screen.getByText(BUYER)).toBeInTheDocument();
    // Face value obligations + net discount fee both show the amount.
    expect(screen.getAllByText("100.00 USDC").length).toBeGreaterThan(0);
    expect(screen.getByText(/Obligation Parties/i)).toBeInTheDocument();
    expect(screen.getByText(/Escrow Security Vault/i)).toBeInTheDocument();
    expect(screen.getByText(/Maturity Parameters/i)).toBeInTheDocument();
    expect(screen.getByText(/Share Invoice/i)).toBeInTheDocument();

    const whatsapp = screen.getByText("WhatsApp").closest("a");
    expect(whatsapp).toHaveAttribute(
      "href",
      expect.stringMatching(/^https:\/\/wa\.me\//),
    );
    const telegram = screen.getByText("Telegram").closest("a");
    expect(telegram).toHaveAttribute(
      "href",
      expect.stringMatching(/^https:\/\/t\.me\/share\/url/),
    );
  });

  it("hides action buttons when the wallet is not connected", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(screen.queryByText(/Available Action/i)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /MARK GOODS SHIPPED/i }),
    ).not.toBeInTheDocument();
  });

  it("shows MARK GOODS SHIPPED for a connected issuer on a funded invoice", () => {
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: ISSUER,
        connected: true,
        network: "testnet",
        token: null,
        role: "issuer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(
      screen.getByRole("button", { name: /MARK GOODS SHIPPED/i }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /CONFIRM DELIVERY/i }),
    ).not.toBeInTheDocument();
  });

  it("shows CONFIRM DELIVERY for a connected buyer on an active invoice", () => {
    vi.mocked(useInvoice).mockReturnValue({
      invoice: makeInvoice({ status: "Active" }),
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: BUYER,
        connected: true,
        network: "testnet",
        token: null,
        role: "buyer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(
      screen.getByRole("button", { name: /CONFIRM DELIVERY/i }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /MARK GOODS SHIPPED/i }),
    ).not.toBeInTheDocument();
  });

  it("shows REPAY INVOICE for a connected buyer on a confirmed invoice", () => {
    vi.mocked(useInvoice).mockReturnValue({
      invoice: makeInvoice({ status: "Confirmed" }),
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: BUYER,
        connected: true,
        network: "testnet",
        token: null,
        role: "buyer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(
      screen.getByRole("button", { name: /REPAY INVOICE/i }),
    ).toBeInTheDocument();
  });

  it("shows DEFAULT INVOICE for a connected user on an overdue confirmed invoice", () => {
    vi.mocked(useInvoice).mockReturnValue({
      invoice: makeInvoice({
        status: "Confirmed",
        dueDate: nowSecs - 24 * 3600,
      }),
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: ISSUER,
        connected: true,
        network: "testnet",
        token: null,
        role: "issuer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(screen.getByText("OVERDUE")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /DEFAULT INVOICE/i }),
    ).toBeInTheDocument();
  });

  it("does not show role-gated buttons for the wrong role", () => {
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: BUYER,
        connected: true,
        network: "testnet",
        token: null,
        role: "buyer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    // Funded invoice + buyer role: only the issuer may mark goods shipped.
    expect(
      screen.queryByRole("button", { name: /MARK GOODS SHIPPED/i }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/Available Action/i)).not.toBeInTheDocument();
  });

  it("copies the invoice ID to the clipboard", async () => {
    const writeText = vi
      .mocked(navigator.clipboard.writeText)
      .mockResolvedValue(undefined);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    fireEvent.click(screen.getByLabelText("Copy invoice ID"));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(INVOICE_ID));
  });

  it("exposes a copyable buyer payment reference and makes it copyable", async () => {
    const writeText = vi
      .mocked(navigator.clipboard.writeText)
      .mockResolvedValue(undefined);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    const refButton = screen.getByRole("button", {
      name: "Copy buyer payment reference",
    });
    expect(refButton).toHaveTextContent("COPY");
    expect(
      screen.getByText(
        /Off-chain fiat or wire transfers do not automatically settle/i,
      ),
    ).toBeInTheDocument();

    fireEvent.click(refButton);
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(
        `TT-PAY-${INVOICE_ID.slice(0, 16).toUpperCase()}`,
      ),
    );
    await waitFor(() => expect(refButton).toHaveTextContent("COPIED"));
  });

  it("handles boundary conditions for empty or truncated invoice IDs in buyer payment references", async () => {
    const writeText = vi
      .mocked(navigator.clipboard.writeText)
      .mockResolvedValue(undefined);

    vi.mocked(useInvoice).mockReturnValue({
      invoice: makeInvoice({ id: "short" }),
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);

    render(<InvoiceDetailClient invoiceId="short" />);

    const refButton = screen.getByRole("button", {
      name: "Copy buyer payment reference",
    });
    expect(screen.getByText(/TT-PAY-SHORT/i)).toBeInTheDocument();

    fireEvent.click(refButton);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("TT-PAY-SHORT"));
  });

  it("gives the issuer and buyer copy buttons distinct accessible names", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    // #1003: both buttons show "COPY", so the accessible name must identify
    // the address being copied.
    const issuerButton = screen.getByRole("button", {
      name: "Copy issuer address",
    });
    const buyerButton = screen.getByRole("button", {
      name: "Copy buyer address",
    });

    expect(issuerButton).toHaveTextContent("COPY");
    expect(buyerButton).toHaveTextContent("COPY");
    expect(issuerButton).not.toBe(buyerButton);
  });

  it("copies issuer and buyer addresses to the clipboard", async () => {
    const writeText = vi
      .mocked(navigator.clipboard.writeText)
      .mockResolvedValue(undefined);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    const issuerButton = screen.getByRole("button", {
      name: "Copy issuer address",
    });
    const buyerButton = screen.getByRole("button", {
      name: "Copy buyer address",
    });

    fireEvent.click(issuerButton);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(ISSUER));
    await waitFor(() => expect(issuerButton).toHaveTextContent("COPIED"));
    expect(buyerButton).toHaveTextContent("COPY");

    fireEvent.click(buyerButton);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(BUYER));
    await waitFor(() => expect(buyerButton).toHaveTextContent("COPIED"));
    // The single copiedKey state means the previous button resets.
    expect(issuerButton).toHaveTextContent("COPY");

    // The shared live region (not the invoice-status badge, which is also a
    // status role) carries the announcement.
    expect(screen.getByText("Copied")).toBeInTheDocument();
  });

  it("announces a clipboard failure instead of rejecting", async () => {
    vi.mocked(navigator.clipboard.writeText).mockRejectedValueOnce(
      new Error("Clipboard permission denied"),
    );

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    const issuerButton = screen.getByRole("button", {
      name: "Copy issuer address",
    });
    fireEvent.click(issuerButton);

    await waitFor(() =>
      expect(screen.getByText("Copy failed")).toBeInTheDocument(),
    );
    // The short visible label is kept and the failure is conveyed by the
    // shared live region, not by an unhandled rejection.
    expect(issuerButton).toHaveTextContent("COPY");
  });

  it("copies the invoice link to the clipboard once the URL is available", async () => {
    const writeText = vi
      .mocked(navigator.clipboard.writeText)
      .mockResolvedValue(undefined);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    const copyLinkButton = await screen.findByRole("button", {
      name: /Copy Invoice Link/i,
    });
    expect(copyLinkButton).toBeEnabled();

    fireEvent.click(copyLinkButton);
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(window.location.href),
    );
    expect(await screen.findByText("LINK COPIED")).toBeInTheDocument();
  });

  it("calls shipInvoice and shows the pending modal with the returned tx hash", async () => {
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: ISSUER,
        connected: true,
        network: "testnet",
        token: null,
        role: "issuer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    fireEvent.click(
      screen.getByRole("button", { name: /MARK GOODS SHIPPED/i }),
    );

    expect(
      screen.getByText(/Marking goods as shipped\.\.\./i),
    ).toBeInTheDocument();

    await waitFor(() =>
      expect(mockShipInvoice).toHaveBeenCalledWith({ invoiceId: INVOICE_ID }),
    );
    await waitFor(() =>
      expect(screen.getByText("ship-tx-hash")).toBeInTheDocument(),
    );
    expect(mockRefetch).toHaveBeenCalled();
  });

  it("shows the error message and closes the pending modal when an action fails", async () => {
    mockShipInvoice.mockRejectedValue(new Error("Ship failed"));
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: ISSUER,
        connected: true,
        network: "testnet",
        token: null,
        role: "issuer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    fireEvent.click(
      screen.getByRole("button", { name: /MARK GOODS SHIPPED/i }),
    );

    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent("Ship failed"),
    );
    expect(
      screen.queryByText(/Marking goods as shipped\.\.\./i),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("shows a Download PDF button without a connected wallet", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(screen.getByRole("button", { name: /Download PDF/i })).toBeEnabled();
  });

  it("exports the loaded invoice as a PDF", async () => {
    vi.mocked(generateInvoicePdf).mockResolvedValue(undefined);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    fireEvent.click(screen.getByRole("button", { name: /Download PDF/i }));

    await waitFor(() =>
      expect(generateInvoicePdf).toHaveBeenCalledWith(
        expect.objectContaining({ id: INVOICE_ID, status: "Funded" }),
      ),
    );
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /Download PDF/i }),
      ).toBeEnabled(),
    );
  });

  it("shows a loading state while the PDF is being generated", async () => {
    let releasePdf: (() => void) | undefined;
    vi.mocked(generateInvoicePdf).mockReturnValue(
      new Promise<void>((resolve) => {
        releasePdf = () => resolve();
      }),
    );

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    fireEvent.click(screen.getByRole("button", { name: /Download PDF/i }));

    const exportingButton = await screen.findByRole("button", {
      name: /Generating PDF/i,
    });
    expect(exportingButton).toBeDisabled();
    expect(exportingButton).toHaveAttribute("aria-busy", "true");

    releasePdf?.();

    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /Download PDF/i }),
      ).toBeEnabled(),
    );
  });

  it("surfaces PDF generation failures", async () => {
    vi.mocked(generateInvoicePdf).mockRejectedValue(new Error("PDF failed"));

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    fireEvent.click(screen.getByRole("button", { name: /Download PDF/i }));

    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent("PDF failed"),
    );
    expect(screen.getByRole("button", { name: /Download PDF/i })).toBeEnabled();
  });

  it("allows a connected user to mute and unmute an invoice locally", async () => {
    vi.mocked(useWalletStore).mockImplementation(((selector: any) => {
      const state = {
        address: ISSUER,
        connected: true,
        network: "testnet",
        token: null,
        role: "issuer",
      };
      return selector ? selector(state) : state;
    }) as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    expect(screen.getByText(/Notification Muting/i)).toBeInTheDocument();
    const muteButton = screen.getByRole("button", {
      name: /Mute Invoice Notifications/i,
    });
    expect(muteButton).toBeInTheDocument();

    fireEvent.click(muteButton);

    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /Unmute Invoice Notifications/i }),
      ).toBeInTheDocument(),
    );

    fireEvent.click(
      screen.getByRole("button", { name: /Unmute Invoice Notifications/i }),
    );

    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /Mute Invoice Notifications/i }),
      ).toBeInTheDocument(),
    );
  });

  it("hides the invoice muting control when no wallet is connected", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);
    expect(screen.queryByText(/Notification Muting/i)).not.toBeInTheDocument();
  });

  it("renders expected vs. actual settlement for a repaid invoice in read-only mode without exposing actions", () => {
    vi.mocked(useInvoice).mockReturnValue({
      invoice: makeInvoice({
        status: "Repaid",
        faceValue: 10_000_000_000n,
        discountBps: 200,
        fundedAmount: 9_800_000_000n,
        repaidAt: nowSecs - 60,
      }),
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);

    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);

    // Disconnected viewer sees read-only settlement comparison but no mutation actions.
    expect(screen.queryByText(/Available Action/i)).not.toBeInTheDocument();
    const settlementRegion = screen
      .getByRole("heading", {
        name: /Expected vs\. Actual Settlement/i,
        level: 2,
      })
      .closest("section")!;
    expect(
      within(settlementRegion).getByText(/Discount \(2\.00%\)/i),
    ).toBeInTheDocument();
    expect(
      within(settlementRegion).getByText(/Advance \(Proceeds\)/i),
    ).toBeInTheDocument();
    expect(within(settlementRegion).getAllByText("980.00 USDC")).toHaveLength(
      2,
    );
    expect(within(settlementRegion).getAllByText("20.00 USDC")).toHaveLength(2);
    expect(
      within(settlementRegion).getAllByText("1,000.00 USDC").length,
    ).toBeGreaterThanOrEqual(4);
    expect(
      within(settlementRegion).getByText(/No refund required/i),
    ).toBeInTheDocument();
  });

  it("labels pending settlement values for an active unfunded fixture and surfaces invalid financial terms safely", () => {
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);
    const settlementRegion = screen
      .getByRole("heading", {
        name: /Expected vs\. Actual Settlement/i,
        level: 2,
      })
      .closest("section")!;
    expect(within(settlementRegion).getByText("5.00 USDC")).toBeInTheDocument();
    expect(
      within(settlementRegion).getByText("95.00 USDC"),
    ).toBeInTheDocument();
    for (const rowLabel of [
      /Discount \(5\.00%\)/i,
      /Advance \(Proceeds\)/i,
      /^Repayment$/i,
      /^Refund$/i,
    ]) {
      const row = within(settlementRegion).getByText(rowLabel).closest("tr")!;
      expect(within(row).getAllByText("Pending").length).toBeGreaterThanOrEqual(
        1,
      );
    }

    vi.mocked(useInvoice).mockReturnValue({
      invoice: makeInvoice({ faceValue: 0n }),
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    } as any);
    render(<InvoiceDetailClient invoiceId={INVOICE_ID} />);
    expect(screen.getByRole("alert")).toHaveTextContent(
      /Unable to compute settlement comparison/i,
    );
  });
});
