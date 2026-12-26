import React from "react";
import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { SettlementComparison } from "./SettlementComparison";

const invoice = {
  faceValue: 1_000_000_000n,
  fundedAmount: 950_000_000n,
  discountBps: 500,
  asset: "USDC" as const,
};

describe("SettlementComparison", () => {
  it("shows face value, advance, discount, repayment and refund with pending labels", () => {
    render(<SettlementComparison invoice={{ ...invoice, status: "Active" }} />);

    expect(
      within(screen.getByTestId("settlement-face-value")).getByText(
        "100.00 USDC",
      ),
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId("settlement-advance")).getByText("95.00 USDC"),
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId("settlement-discount")).getByText("5.00 USDC"),
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId("settlement-repayment")).getByText(
        /pending repayment/i,
      ),
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId("settlement-refund")).getByText(
        /pending repayment/i,
      ),
    ).toBeInTheDocument();
  });

  it("labels expected values as pending funding for an unfunded invoice", () => {
    render(
      <SettlementComparison
        invoice={{ ...invoice, fundedAmount: 0n, status: "Listed" }}
      />,
    );
    expect(
      within(screen.getByTestId("settlement-advance")).getByText(
        /pending funding/i,
      ),
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId("settlement-discount")).getByText("5.00 USDC"),
    ).toBeInTheDocument();
  });

  it("shows a dash instead of an amount for a defaulted invoice's repayment", () => {
    render(
      <SettlementComparison invoice={{ ...invoice, status: "Defaulted" }} />,
    );
    const repayment = screen.getByTestId("settlement-repayment");
    expect(within(repayment).getByText("—")).toBeInTheDocument();
    expect(within(repayment).getByText(/not repaid/i)).toBeInTheDocument();
  });
});
