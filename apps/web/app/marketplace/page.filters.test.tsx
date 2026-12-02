import React from "react";
import { screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderWithProviders } from "@/test-utils/renderWithProviders";

vi.mock("@/store/wallet", () => ({
  useWalletStore: (selector: any) => {
    const state = {
      connected: false,
      address: null,
      role: null,
    };
    return selector ? selector(state) : state;
  },
}));

vi.mock("@/hooks/useProfile", () => ({
  useProfile: vi.fn(() => ({
    isVerified: false,
    profile: null,
    isProfileLoading: false,
    isVerifiedLoading: false,
  })),
}));

// Face values in stroops: 0.1, 1 and 10 units.
const { mockInvoices, mockUseInvoiceList, mockUseAllInvoices } = vi.hoisted(
  () => {
    const mockInvoices = [
      { id: 1, faceValue: 1_000_000n, discountBps: 100, status: "Pending" },
      { id: 2, faceValue: 10_000_000n, discountBps: 300, status: "Pending" },
      { id: 3, faceValue: 100_000_000n, discountBps: 100, status: "Pending" },
    ];
    return {
      mockInvoices,
      // A single server page: the API cannot filter by amount or discount.
      mockUseInvoiceList: vi.fn(() => ({
        invoices: mockInvoices,
        isLoading: false,
        total: 3,
        totalPages: 1,
      })),
      mockUseAllInvoices: vi.fn(() => ({
        invoices: mockInvoices,
        isLoading: false,
      })),
    };
  },
);

vi.mock("@/hooks/useInvoices", () => ({
  useInvoiceList: mockUseInvoiceList,
  useAllInvoices: mockUseAllInvoices,
}));

vi.mock("@/hooks/usePool", () => ({
  usePool: vi.fn(() => ({
    stats: { availableLiquidity: 0n },
    isStatsLoading: false,
  })),
}));

vi.mock("@/components/shared/PageLayout", () => ({
  PageLayout: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/invoice/InvoiceTable", () => ({
  InvoiceTable: ({
    invoices,
    pagination,
  }: {
    invoices: { id: number }[];
    pagination?: {
      page: number;
      total: number;
      totalPages: number;
      onPageChange: (page: number) => void;
      onLimitChange: (limit: number) => void;
    };
  }) => (
    <div>
      <ul data-testid="invoice-table">
        {invoices.map((inv) => (
          <li key={inv.id}>invoice-{inv.id}</li>
        ))}
      </ul>
      {pagination && (
        <>
          <span data-testid="table-total">{pagination.total}</span>
          <span data-testid="table-pages">{pagination.totalPages}</span>
          <button onClick={() => pagination.onLimitChange(1)}>limit-1</button>
          <button onClick={() => pagination.onPageChange(pagination.page + 1)}>
            next-page
          </button>
        </>
      )}
    </div>
  ),
}));

vi.mock("@/components/invoice/InvoiceCard", () => ({
  InvoiceCard: () => null,
}));

import Marketplace from "@/app/marketplace/page";

const visibleIds = () =>
  Array.from(screen.getByTestId("invoice-table").querySelectorAll("li")).map(
    (li) => li.textContent,
  );

describe("Marketplace value filters", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("does not crash when Min Value has more than 7 decimals", () => {
    renderWithProviders(<Marketplace />);

    fireEvent.change(screen.getByLabelText("Min Value"), {
      target: { value: "0.123456789" },
    });

    // 0.123456789 rounds to 1_234_568 stroops: only the 0.1 invoice drops out.
    expect(visibleIds()).toEqual(["invoice-3", "invoice-2"]);
  });

  it("does not crash when Max Value has more than 7 decimals", () => {
    renderWithProviders(<Marketplace />);

    fireEvent.change(screen.getByLabelText("Max Value"), {
      target: { value: "5.12345678" },
    });

    expect(visibleIds()).toEqual(["invoice-2", "invoice-1"]);
  });

  it("ignores negative input instead of filtering or throwing", () => {
    renderWithProviders(<Marketplace />);

    fireEvent.change(screen.getByLabelText("Max Value"), {
      target: { value: "-5" },
    });

    expect(visibleIds()).toEqual(["invoice-3", "invoice-2", "invoice-1"]);
  });

  it("does not apply value filters to a single server page", () => {
    renderWithProviders(<Marketplace />);

    fireEvent.change(screen.getByLabelText("Max Value"), {
      target: { value: "5" },
    });

    // The full set is fetched and filtered; the paged query is disabled.
    expect(mockUseAllInvoices).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: true }),
    );
    expect(mockUseInvoiceList).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: false }),
    );
  });

  it("keeps totals and pages consistent while paginating a filtered set", () => {
    renderWithProviders(<Marketplace />);

    // Max discount 200 bps excludes invoice-2 (300 bps): 2 matches remain.
    fireEvent.change(screen.getByLabelText("Maximum discount rate"), {
      target: { value: "200" },
    });
    fireEvent.click(screen.getByText("limit-1"));

    expect(screen.getByTestId("table-total")).toHaveTextContent("2");
    expect(screen.getByTestId("table-pages")).toHaveTextContent("2");
    expect(visibleIds()).toEqual(["invoice-3"]);

    fireEvent.click(screen.getByText("next-page"));
    expect(screen.getByTestId("table-total")).toHaveTextContent("2");
    expect(visibleIds()).toEqual(["invoice-1"]);
    expect(mockInvoices).toHaveLength(3);
  });

  it("uses server pagination when no value filter is active", () => {
    window.localStorage.setItem(
      "trusttrove:marketplace:filters",
      JSON.stringify({
        statusFilter: "Listed",
        minAmount: "",
        maxAmount: "",
        maxDiscount: "",
      }),
    );
    renderWithProviders(<Marketplace />);

    expect(mockUseInvoiceList).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: true, page: 1 }),
    );
    expect(screen.getByTestId("table-total")).toHaveTextContent("3");
  });
});
