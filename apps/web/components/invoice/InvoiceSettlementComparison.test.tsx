import React from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";
import { InvoiceSettlementComparison } from "./InvoiceSettlementComparison";
import type { InvoiceWithSettlementMetadata } from "@/hooks/useInvoiceSettlement";

const ISSUER = "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB";
const BUYER = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5";
const INVOICE_ID =
  "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2";

const nowSecs = 1_735_603_200;

function makeInvoice(
  overrides: Partial<InvoiceWithSettlementMetadata> = {},
): InvoiceWithSettlementMetadata {
  return {
    id: INVOICE_ID,
    issuer: ISSUER,
    buyer: BUYER,
    faceValue: 10_000_000_000n, // 1,000.00 USDC
    asset: "USDC",
    discountBps: 200, // 2.00%
    fundedAmount: 9_800_000_000n, // 980.00 USDC
    dueDate: nowSecs + 30 * 86_400,
    status: "Repaid",
    createdAt: nowSecs,
    fundedAt: nowSecs + 100,
    shippedAt: nowSecs + 200,
    issuerConfirmed: true,
    buyerConfirmed: true,
    repaidAt: nowSecs + 300,
    ...overrides,
  };
}

describe("InvoiceSettlementComparison", () => {
  it("renders expected and actual settlement rows for a repaid invoice", async () => {
    const { container } = render(
      <InvoiceSettlementComparison invoice={makeInvoice()} />,
    );

    expect(
      screen.getByRole("heading", {
        name: /Expected vs\. Actual Settlement/i,
        level: 2,
      }),
    ).toBeInTheDocument();

    const table = screen.getByRole("table");
    expect(within(table).getByText(/Face Value/i)).toBeInTheDocument();
    expect(within(table).getByText(/Discount \(2\.00%\)/i)).toBeInTheDocument();
    expect(
      within(table).getByText(/Advance \(Proceeds\)/i),
    ).toBeInTheDocument();
    expect(within(table).getByText(/^Repayment$/i)).toBeInTheDocument();
    expect(within(table).getByText(/^Refund$/i)).toBeInTheDocument();

    expect(
      within(table).getAllByText("1,000.00 USDC").length,
    ).toBeGreaterThanOrEqual(4);
    expect(within(table).getAllByText("980.00 USDC")).toHaveLength(2);
    expect(within(table).getAllByText("20.00 USDC")).toHaveLength(2);
    expect(
      within(table).getAllByText("0.00 USDC").length,
    ).toBeGreaterThanOrEqual(4);

    expect(await axe(container)).toHaveNoViolations();
  });

  it("displays explicit refund and variance when actual repayment and advance diverge", () => {
    render(
      <InvoiceSettlementComparison
        invoice={makeInvoice({
          fundedAmount: 9_500_000_000n,
          repaidAmount: 10_250_000_000n,
        })}
      />,
    );

    expect(screen.getByText("950.00 USDC")).toBeInTheDocument();
    expect(screen.getByText("-30.00 USDC")).toBeInTheDocument();
    expect(screen.getByText("1,025.00 USDC")).toBeInTheDocument();
    expect(screen.getByText("25.00 USDC")).toBeInTheDocument();
    expect(screen.getAllByText("+25.00 USDC")).toHaveLength(2);
  });

  it("labels unfinalized values as Pending before funding and repayment", () => {
    render(
      <InvoiceSettlementComparison
        invoice={makeInvoice({
          status: "Listed",
          fundedAmount: 0n,
          fundedAt: null,
          shippedAt: null,
          issuerConfirmed: false,
          buyerConfirmed: false,
          repaidAt: null,
        })}
      />,
    );

    // Discount, Advance, Repayment, and Refund all label Pending before settlement.
    for (const rowLabel of [
      /Discount \(2\.00%\)/i,
      /Advance \(Proceeds\)/i,
      /^Repayment$/i,
      /^Refund$/i,
    ]) {
      const row = screen.getByText(rowLabel).closest("tr")!;
      expect(within(row).getAllByText("Pending").length).toBeGreaterThanOrEqual(
        1,
      );
    }
    expect(screen.getAllByText("Pending funding")).toHaveLength(2);
    expect(screen.getByText("Pending repayment")).toBeInTheDocument();
    expect(screen.getByText("Pending settlement")).toBeInTheDocument();
  });

  it("toggles calculation details on user interaction", () => {
    render(<InvoiceSettlementComparison invoice={makeInvoice()} />);

    const toggleButton = screen.getByRole("button", {
      name: /Show calculation details/i,
    });
    expect(toggleButton).toHaveAttribute("aria-expanded", "false");
    expect(
      screen.queryByText(/Agreed Discount Rate:/i),
    ).not.toBeInTheDocument();

    fireEvent.click(toggleButton);

    expect(
      screen.getByRole("button", { name: /Hide calculation details/i }),
    ).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText(/Agreed Discount Rate:/i)).toBeInTheDocument();
    expect(screen.getByText(/200 bps \(2\.00%\)/i)).toBeInTheDocument();
    expect(
      screen.getByText(/1,000\.00 USDC − 20\.00 USDC = 980\.00 USDC/i),
    ).toBeInTheDocument();
  });

  it("renders an empty boundary state when invoice is missing", () => {
    render(<InvoiceSettlementComparison invoice={null} />);

    expect(
      screen.getByText(/No settlement data available for this invoice\./i),
    ).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("renders an accessible alert for invalid invoice financial terms", () => {
    render(
      <InvoiceSettlementComparison invoice={makeInvoice({ faceValue: 0n })} />,
    );

    expect(screen.getByRole("alert")).toHaveTextContent(
      /Unable to compute settlement comparison: Invoice face value must be greater than zero\./i,
    );
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });
});
