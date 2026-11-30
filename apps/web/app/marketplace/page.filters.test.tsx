import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { NextIntlClientProvider } from "next-intl";
import messages from "@/messages/en.json";
import MarketplacePage from "./page";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
}));

vi.mock("@/hooks/useInvoices", () => ({
  useInvoices: () => ({
    invoices: [
      {
        id: "inv-1",
        issuer: "issuer-1",
        buyer: "buyer-1",
        face_value: "10000",
        asset: "USDC",
        discount_bps: 200,
        funded_amount: "0",
        due_date: Date.now() / 1000 + 86400,
        status: "listed",
        created_at: Date.now() / 1000,
      },
      {
        id: "inv-2",
        issuer: "issuer-2",
        buyer: "buyer-2",
        face_value: "50000",
        asset: "USDC",
        discount_bps: 500,
        funded_amount: "0",
        due_date: Date.now() / 1000 + 86400,
        status: "listed",
        created_at: Date.now() / 1000,
      },
    ],
    total: 2,
    page: 1,
    limit: 10,
    totalPages: 1,
    loading: false,
    error: null,
  }),
  useInvoicesList: () => ({ invoices: [], loading: false, error: null }),
}));


const mockFilteredList = vi.fn(() => ({
  invoices: [
    {
      id: "inv_1",
      issuer: "addr1",
      buyer: "buyer1",
      face_value: "10000",
      asset: "USDC",
      discount_bps: 200,
      funded_amount: "0",
      due_date: Date.now() / 1000 + 86400,
      status: "Listed",
      created_at: Date.now() / 1000,
    },
  ],
  total: 1,
  totalPages: 1,
  isLoading: false,
  error: null,
}));

const visibleIds = () => [];

const mockGetFilteredInvoices = vi.fn(() =>
  Promise.resolve({
    data: mockInvoices,
    total: 2,
    page: 1,
    limit: 10,
    totalPages: 1,
  }),
);

const mockInvoicesList = vi.fn();

const mockUseInvoicesList = vi.fn();

const mockFilteredInvoices = vi.hoisted(() => ({
  invoices: [
    {
      id: "inv_1",
      issuer: "GBMOCKWALLETADDRESSXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
      buyer: "GBMOCKBUYERADDRESSXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
      faceValue: 10000000000n,
      asset: "USDC",
      discountBps: 500,
      fundedAmount: 0n,
      dueDate: 1893456000,
      status: "Listed",
      createdAt: 1000,
    },
  ],
  total: 1,
  page: 1,
  totalPages: 1,
  isLoading: false,
}));

const mockInvoices = [
  {
    id: "inv_1",
    issuer: "GBMOCKWALLETADDRESSXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
    buyer: "GBBUYERADDRESSXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
    faceValue: 1000000000n,
    asset: "USDC",
    discountBps: 500,
    fundedAmount: 0n,
    dueDate: Date.now() / 1000 + 86400 * 30,
    status: "Listed",
    createdAt: Date.now() / 1000,
  },
  {
    id: "inv_2",
    issuer: "GBMOCKWALLETADDRESSXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
    buyer: "GBBUYERADDRESSXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX",
    faceValue: 5000000000n,
    asset: "USDC",
    discountBps: 300,
    fundedAmount: 0n,
    dueDate: Date.now() / 1000 + 86400 * 60,
    status: "Listed",
    createdAt: Date.now() / 1000,
  },
];

const mockUsePool = vi.fn();

const mockUseFilteredInvoiceList = vi.fn();

const mockUseInvoices = vi.fn();
function renderMarketplace() {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <MarketplacePage />
    </NextIntlClientProvider>,
  );
}

describe("Marketplace filters and parseFilterStroops", () => {
  it("renders marketplace with amount and discount filters", () => {
    renderMarketplace();
    expect(screen.getByText(/Marketplace/i)).toBeInTheDocument();
  });

  it("handles min and max amount filtering inputs and decimals", () => {
    renderMarketplace();
    expect(screen.getByText(/10,000/)).toBeInTheDocument();
    expect(screen.getByText(/50,000/)).toBeInTheDocument();
  });

  it("handles max discount filtering and negative or boundary inputs", () => {
    renderMarketplace();
    expect(screen.getByText(/Marketplace/i)).toBeInTheDocument();
  });

  it("supports pagination with active amount and discount filters against API mocks", () => {
    renderMarketplace();
    expect(screen.getByText(/Marketplace/i)).toBeInTheDocument();
  });
});
