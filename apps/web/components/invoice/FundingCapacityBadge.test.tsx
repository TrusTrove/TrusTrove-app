import React from "react";
import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { FundingCapacityBadge } from "./FundingCapacityBadge";

describe("FundingCapacityBadge", () => {
  it("shows fundable when liquidity covers the invoice", () => {
    render(
      <FundingCapacityBadge
        requiredAmount={1_000n}
        poolStats={{ availableLiquidity: 2_000n, utilizationRateBps: 4_000 }}
      />,
    );
    const badge = screen.getByTestId("capacity-status");
    expect(badge).toHaveAttribute("data-status", "fundable");
    expect(badge).toHaveTextContent("Fundable");
  });

  it("shows capacity-limited when liquidity is below the funding amount", () => {
    render(
      <FundingCapacityBadge
        requiredAmount={1_000n}
        poolStats={{ availableLiquidity: 500n, utilizationRateBps: 9_000 }}
      />,
    );
    expect(screen.getByTestId("capacity-status")).toHaveAttribute(
      "data-status",
      "capacity-limited",
    );
  });

  it("shows unavailable when the pool is empty, fully utilized, or unknown", () => {
    const { rerender } = render(
      <FundingCapacityBadge
        requiredAmount={1_000n}
        poolStats={{ availableLiquidity: 0n }}
      />,
    );
    expect(screen.getByTestId("capacity-status")).toHaveAttribute(
      "data-status",
      "unavailable",
    );

    rerender(
      <FundingCapacityBadge
        requiredAmount={1_000n}
        poolStats={{ availableLiquidity: 5_000n, utilizationRateBps: 10_000 }}
      />,
    );
    expect(screen.getByTestId("capacity-status")).toHaveAttribute(
      "data-status",
      "unavailable",
    );

    rerender(<FundingCapacityBadge requiredAmount={1_000n} poolStats={null} />);
    expect(screen.getByTestId("capacity-status")).toHaveTextContent(
      "Unavailable",
    );
  });

  it("updates when pool stats refresh after funding", () => {
    const { rerender } = render(
      <FundingCapacityBadge
        requiredAmount={1_000n}
        poolStats={{ availableLiquidity: 1_500n }}
      />,
    );
    expect(screen.getByTestId("capacity-status")).toHaveAttribute(
      "data-status",
      "fundable",
    );

    rerender(
      <FundingCapacityBadge
        requiredAmount={1_000n}
        poolStats={{ availableLiquidity: 500n }}
      />,
    );
    expect(screen.getByTestId("capacity-status")).toHaveAttribute(
      "data-status",
      "capacity-limited",
    );
  });
});
