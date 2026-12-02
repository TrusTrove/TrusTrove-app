/**
 * Truncates a blockchain address for display, showing the first 6 and last 4 characters.
 *
 * @param addr - The full address string to truncate.
 * @returns The truncated address with ellipsis, or an empty string if the input is falsy.
 *
 * @example
 * ```ts
 * truncateAddress("GBBD47IF6LZ72Y..."); // "GBBD47...Y..."
 * ```
 */
export function truncateAddress(addr: string): string {
  if (!addr) return "";
  return `${addr.slice(0, 6)}...${addr.slice(-4)}`;
}

export interface PoolLiquidityStats {
  /** USDC (stroops) the pool can still deploy into new invoices. */
  availableLiquidity: bigint;
  /** Share of pool capital already deployed, in basis points (10000 = 100%). */
  utilizationRateBps?: number;
}

export type FundingCapacityStatus =
  | "fundable"
  | "capacity-limited"
  | "unavailable";

/**
 * Classifies whether the pool can fund an invoice right now.
 *
 * - `fundable`: available liquidity covers the full funding amount.
 * - `capacity-limited`: some liquidity is free but less than the invoice needs.
 * - `unavailable`: no free liquidity, the pool is fully utilized, or pool
 *   stats are unknown/invalid.
 *
 * @param requiredAmount - Stroops the pool must pay out to fund the invoice.
 * @param poolStats - Current pool liquidity and utilization.
 */
export function getFundingCapacityStatus(
  requiredAmount: bigint,
  poolStats?: PoolLiquidityStats | null,
): FundingCapacityStatus {
  if (
    !poolStats ||
    typeof poolStats.availableLiquidity !== "bigint" ||
    poolStats.availableLiquidity <= 0n ||
    requiredAmount <= 0n ||
    (poolStats.utilizationRateBps ?? 0) >= 10_000
  ) {
    return "unavailable";
  }
  return poolStats.availableLiquidity >= requiredAmount
    ? "fundable"
    : "capacity-limited";
}
