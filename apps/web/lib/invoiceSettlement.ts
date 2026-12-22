import { STROOP_DIVISOR } from "@/lib/assets";
import type { AssetType } from "@/lib/assets";

const BPS_DENOMINATOR = 10_000n;
const STROOP_SCALE = BigInt(STROOP_DIVISOR);
const STROOP_DECIMALS = String(STROOP_DIVISOR).length - 1;

/** Whether a settlement value is final, still expected, or not applicable. */
export type SettlementState = "settled" | "pending" | "none";

export interface SettlementLine {
  /** Exact amount in stroops, or `null` when no figure can be stated yet. */
  amount: bigint | null;
  state: SettlementState;
  /** Short label shown under the value, e.g. "Pending repayment". */
  note: string;
}

export interface SettlementBreakdown {
  faceValue: bigint;
  advance: SettlementLine;
  discount: SettlementLine;
  repayment: SettlementLine;
  refund: SettlementLine;
}

export interface SettlementInput {
  faceValue: bigint;
  fundedAmount: bigint;
  discountBps: number;
  status: string;
}

const FUNDED_STATUSES = new Set([
  "Funded",
  "Active",
  "Confirmed",
  "Repaid",
  "Defaulted",
]);

/**
 * Formats a stroop amount exactly (no floating point), always showing at least
 * two decimals and trimming trailing zeros beyond that.
 */
export function formatExactAmount(
  amount: bigint,
  asset: AssetType = "USDC",
): string {
  const negative = amount < 0n;
  const abs = negative ? -amount : amount;
  const whole = (abs / STROOP_SCALE).toString();
  const wholeGrouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  let fraction = (abs % STROOP_SCALE).toString().padStart(STROOP_DECIMALS, "0");
  fraction = fraction.replace(/0+$/, "").padEnd(2, "0");
  return `${negative ? "-" : ""}${wholeGrouped}.${fraction} ${asset}`;
}

/**
 * Compares what was agreed (face value and discount) with what has actually
 * happened to the invoice. All arithmetic is done on `bigint` stroops, so
 * advance + discount always equals the face value exactly.
 *
 * - Once the invoice is funded, the advance is the funded amount and the
 *   discount is the face value minus that advance.
 * - Before funding, the advance and discount are the amounts the agreed
 *   discount (basis points, rounded down) would produce, labelled as pending.
 * - Repayment is settled only when the invoice is Repaid; a Defaulted invoice
 *   is reported as not repaid.
 * - The indexer records no refund amount, so a refund is shown as none once
 *   the invoice is Repaid and pending before then.
 */
export function computeSettlement(input: SettlementInput): SettlementBreakdown {
  const { faceValue, fundedAmount, status } = input;
  const bps = BigInt(
    Math.min(Math.max(Math.trunc(input.discountBps) || 0, 0), 10_000),
  );
  const funded = FUNDED_STATUSES.has(status) && fundedAmount > 0n;

  let advance: SettlementLine;
  let discount: SettlementLine;
  if (funded) {
    advance = {
      amount: fundedAmount,
      state: "settled",
      note: "Disbursed to issuer",
    };
    discount = {
      amount: faceValue - fundedAmount,
      state: "settled",
      note: `Agreed discount: ${input.discountBps} bps`,
    };
  } else {
    const expectedDiscount = (faceValue * bps) / BPS_DENOMINATOR;
    advance = {
      amount: faceValue - expectedDiscount,
      state: "pending",
      note: "Pending funding (expected)",
    };
    discount = {
      amount: expectedDiscount,
      state: "pending",
      note: `Pending funding (expected, ${input.discountBps} bps)`,
    };
  }

  let repayment: SettlementLine;
  let refund: SettlementLine;
  if (status === "Repaid") {
    repayment = { amount: faceValue, state: "settled", note: "Repaid in full" };
    refund = { amount: 0n, state: "none", note: "No refund recorded" };
  } else if (status === "Defaulted") {
    repayment = { amount: null, state: "none", note: "Not repaid (defaulted)" };
    refund = { amount: null, state: "none", note: "No refund due" };
  } else {
    repayment = {
      amount: faceValue,
      state: "pending",
      note: "Pending repayment (expected)",
    };
    refund = { amount: null, state: "pending", note: "Pending repayment" };
  }

  return { faceValue, advance, discount, repayment, refund };
}
