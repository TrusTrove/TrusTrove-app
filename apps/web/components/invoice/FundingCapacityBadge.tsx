import React from "react";
import {
  getFundingCapacityStatus,
  type FundingCapacityStatus,
  type PoolLiquidityStats,
} from "@/lib/format";

const STATUS_STYLES: Record<FundingCapacityStatus, string> = {
  fundable: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400 border-emerald-500/30",
  "capacity-limited":
    "bg-amber-500/10 text-amber-700 dark:text-amber-400 border-amber-500/30",
  unavailable: "bg-red-500/10 text-red-700 dark:text-red-400 border-red-500/30",
};

const STATUS_LABELS: Record<FundingCapacityStatus, string> = {
  fundable: "Fundable",
  "capacity-limited": "Capacity limited",
  unavailable: "Unavailable",
};

const STATUS_DESCRIPTIONS: Record<FundingCapacityStatus, string> = {
  fundable: "Pool liquidity covers this invoice in full.",
  "capacity-limited":
    "Pool liquidity is below the amount this invoice needs.",
  unavailable: "The pool has no free liquidity for new funding right now.",
};

export interface FundingCapacityBadgeProps {
  /** Stroops the pool must pay out to fund the invoice. */
  requiredAmount: bigint;
  /** Current pool stats; the badge re-renders when these refresh after funding. */
  poolStats?: PoolLiquidityStats | null;
}

/**
 * Shows whether the pool can currently fund an invoice (fundable,
 * capacity-limited or unavailable) from pool liquidity and utilization.
 */
export function FundingCapacityBadge({
  requiredAmount,
  poolStats,
}: FundingCapacityBadgeProps) {
  const status = getFundingCapacityStatus(requiredAmount, poolStats);

  return (
    <div
      data-testid="capacity-status"
      data-status={status}
      className={`flex items-center justify-between gap-2 rounded border px-3 py-2 text-[10px] font-mono ${STATUS_STYLES[status]}`}
    >
      <span className="font-bold uppercase tracking-wider">
        {STATUS_LABELS[status]}
      </span>
      <span className="text-right">{STATUS_DESCRIPTIONS[status]}</span>
    </div>
  );
}
