import { describe, it, expect } from "vitest";
import { NextIntlClientProvider } from "next-intl";
import React from "react";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import InvoiceDetailClient from "../app/invoice/[invoiceId]/InvoiceDetailClient";

describe("InvoiceDetailClient Settlement & Comparison", () => {
  const mockInvoice = {
    id: "1234567890abcdef",
    issuer: "G1234567890",
    buyer: "G0987654321",
    faceValue: "1000000000",
    fundedAmount: "950000000",
    asset: "USDC",
    discountBps: 500,
    dueDate: Math.floor(Date.now() / 1000) + 86400,
    createdAt: Math.floor(Date.now() / 1000) - 86400,
    status: "Active",
    documentHashes: [],
  };

  it("renders expected settlement breakdown and pending labels", () => {
    const queryClient = new QueryClient();
    render(
      <NextIntlClientProvider locale="en" messages={{}}>
      <QueryClientProvider client={queryClient}>
        <InvoiceDetailClient invoiceId="1234567890abcdef" initialInvoice={mockInvoice} />
      </QueryClientProvider>
      </NextIntlClientProvider>
    );
    expect(screen.getByText(/Settlement & Expected vs Actual Proceeds/i)).toBeInTheDocument();
    expect(screen.getByText(/Face Value/i)).toBeInTheDocument();
    expect(screen.getByText(/Advance Amount/i)).toBeInTheDocument();
    expect(screen.getByText(/Discount/i)).toBeInTheDocument();
    expect(screen.getByText(/Pending Repayment/i)).toBeInTheDocument();
  });

  it("handles missing invoice boundary gracefully", () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <NextIntlClientProvider locale="en" messages={{}}>
      <QueryClientProvider client={queryClient}>
        <InvoiceDetailClient invoiceId="nonexistent" initialInvoice={undefined} />
      </QueryClientProvider>
      </NextIntlClientProvider>
    );
    expect(screen.getByText(/Ledger entry not found/i)).toBeInTheDocument();
  });
});
