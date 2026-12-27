import type { Invoice } from "@/types";
import { fundedValueStroops } from "@/lib/assets";
import {
  getFundingCapacityStatus,
  type PoolLiquidityStats,
} from "@/lib/format";

/** The two contract actions that can be blocked: `list_for_financing` and funding. */
export type EligibilityAction = "list" | "fund";

export type EligibilityCode =
  "attested" | "risk-limit" | "pool-capacity" | "not-expired";

export interface EligibilityItem {
  code: EligibilityCode;
  label: string;
  passed: boolean;
  /** Short explanation shown next to the item (the reason when it fails). */
  detail: string;
}

export interface InvoiceEligibility {
  action: EligibilityAction;
  items: EligibilityItem[];
  /** True when at least one check fails. */
  blocked: boolean;
  /** The failing items, in checklist order. */
  reasons: EligibilityItem[];
}

export interface EvaluateEligibilityInput {
  invoice: Pick<
    Invoice,
    | "faceValue"
    | "discountBps"
    | "dueDate"
    | "riskScoreBps"
    | "attestationAgentId"
  >;
  action: EligibilityAction;
  /**
   * Current pool liquidity. `undefined` means pool stats are not available to
   * this view, so the capacity check is left out; `null` (loaded but missing)
   * is treated as unavailable capacity.
   */
  poolStats?: PoolLiquidityStats | null;
  /**
   * The contract's `get_max_listing_risk_score()` in basis points. `null` or
   * `undefined` means the limit is unknown to the web app, so only the
   * contract enforces it.
   */
  maxListingRiskScoreBps?: number | null;
  /** Unix seconds; injectable for tests. */
  nowSecs?: number;
}

/**
 * Reads the listing risk limit mirrored from the contract through
 * `NEXT_PUBLIC_MAX_LISTING_RISK_SCORE_BPS`. Returns `null` when it is unset or
 * not a non-negative integer.
 */
export function getMaxListingRiskScoreBps(): number | null {
  const raw = process.env.NEXT_PUBLIC_MAX_LISTING_RISK_SCORE_BPS;
  if (raw === undefined || raw.trim() === "") return null;
  const value = Number(raw);
  return Number.isInteger(value) && value >= 0 ? value : null;
}

/**
 * Explains whether an invoice can currently be listed or funded: Underwrite
 * attestation present, risk score under the listing limit, pool capacity (fund
 * only) and the invoice not past its due date. The checks mirror what the
 * contract enforces, so a blocked action can show the specific reason instead
 * of an opaque simulation error.
 */
export function evaluateInvoiceEligibility({
  invoice,
  action,
  poolStats,
  maxListingRiskScoreBps,
  nowSecs = Math.floor(Date.now() / 1000),
}: EvaluateEligibilityInput): InvoiceEligibility {
  const items: EligibilityItem[] = [];

  const attested =
    invoice.riskScoreBps != null || Boolean(invoice.attestationAgentId);
  items.push({
    code: "attested",
    label: "Underwrite attestation",
    passed: attested,
    detail: attested
      ? "Attested by Underwrite."
      : "Verification required: no Underwrite attestation exists for this invoice yet.",
  });

  if (
    attested &&
    invoice.riskScoreBps != null &&
    maxListingRiskScoreBps != null
  ) {
    const withinLimit = invoice.riskScoreBps <= maxListingRiskScoreBps;
    items.push({
      code: "risk-limit",
      label: "Risk score within limit",
      passed: withinLimit,
      detail: withinLimit
        ? `Risk score ${invoice.riskScoreBps} bps is within the ${maxListingRiskScoreBps} bps limit.`
        : `Risk score ${invoice.riskScoreBps} bps is above the ${maxListingRiskScoreBps} bps listing limit.`,
    });
  }

  if (action === "fund" && poolStats !== undefined) {
    const capacity = getFundingCapacityStatus(
      fundedValueStroops(invoice.faceValue, invoice.discountBps),
      poolStats,
    );
    items.push({
      code: "pool-capacity",
      label: "Pool capacity",
      passed: capacity === "fundable",
      detail:
        capacity === "fundable"
          ? "Pool liquidity covers this invoice in full."
          : capacity === "capacity-limited"
            ? "Pool liquidity is below the amount this invoice needs."
            : "The pool has no free liquidity for new funding right now.",
    });
  }

  const notExpired = Number(invoice.dueDate) > nowSecs;
  items.push({
    code: "not-expired",
    label: "Not past due date",
    passed: notExpired,
    detail: notExpired
      ? "The due date has not passed."
      : "The due date has passed, so this invoice can no longer be financed.",
  });

  const reasons = items.filter((item) => !item.passed);
  return { action, items, blocked: reasons.length > 0, reasons };
}
