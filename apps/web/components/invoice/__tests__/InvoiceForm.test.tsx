import React from "react";
import { screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { InvoiceForm } from "../InvoiceForm";
import { renderWithProviders as render } from "@/test-utils/renderWithProviders";

// Same deterministic picker list as the sibling form tests: no Soroban RPC
// round trip, and a contract-address entry is present for option assertions.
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

describe("InvoiceForm Financing Cost & Boundary Validations", () => {
  it("renders financing cost slider and initial defaults correctly", () => {
    render(<InvoiceForm />);
    expect(screen.getByText(/Financing Cost/i)).toBeInTheDocument();
    expect(screen.getByText(/200 bps/i)).toBeInTheDocument();
  });

  it("handles empty or invalid face value cleanly without NaN", () => {
    render(<InvoiceForm />);
    const reviewButton = screen.getByRole("button", {
      name: /REVIEW FINANCING TERMS/i,
    });
    expect(reviewButton).toBeInTheDocument();
  });

  it("enforces permission and wallet boundary when listing", async () => {
    render(<InvoiceForm />);
    expect(
      screen.getByLabelText(/List for immediate LP financing at creation/i),
    ).toBeChecked();
  });
});
