import { useMemo } from "react";
import { formatAmount, fundedValueStroops } from "@/lib/assets";
import type { AssetType, Invoice, InvoiceStatus } from "@/types";

const STROOP_DIVISOR_BIGINT = 10_000_000n;
const HALF_CENT_STROOPS = 50_000n;
const CENT_DIVISOR_STROOPS = 100_000n;
const MAX_BPS = 10_000;

/**
 * An {@link Invoice} augmented with optional settlement amounts that an
 * extended indexer payload or test fixture may supply alongside the base
 * contract fields.
 */
export type InvoiceWithSettlementMetadata = Invoice & {
  repaidAmount?: bigint | string | number | null;
  repaid_amount?: bigint | string | number | null;
  refundAmount?: bigint | string | number | null;
  refund_amount?: bigint | string | number | null;
};

export type SettlementRowKey =
  "faceValue" | "discount" | "advance" | "repayment" | "refund";

export type SettlementRowState = "locked" | "settled" | "pending" | "defaulted";

export interface SettlementComparisonRow {
  key: SettlementRowKey;
  label: string;
  expected: string;
  actual: string;
  variance: string;
  state: SettlementRowState;
  note: string;
}

export interface ValidInvoiceSettlement {
  isValid: true;
  asset: AssetType;
  status: InvoiceStatus;
  faceValue: bigint;
  discountBps: number;
  isDiscountAgreed: boolean;
  isPendingFunding: boolean;
  isPendingRepayment: boolean;
  isSettled: boolean;
  expectedDiscount: bigint | null;
  actualDiscount: bigint | null;
  discountVariance: bigint | null;
  expectedAdvance: bigint | null;
  actualAdvance: bigint | null;
  advanceVariance: bigint | null;
  expectedRepayment: bigint;
  actualRepayment: bigint | null;
  repaymentVariance: bigint | null;
  expectedRefund: bigint;
  actualRefund: bigint | null;
  refundVariance: bigint | null;
  expectedProceeds: bigint | null;
  actualProceeds: bigint | null;
  proceedsVariance: bigint | null;
  rows: SettlementComparisonRow[];
  summaryText: string;
}

export interface InvalidInvoiceSettlement {
  isValid: false;
  error: string;
}

export type InvoiceSettlementResult =
  ValidInvoiceSettlement | InvalidInvoiceSettlement;

function parseOptionalBigInt(
  value: unknown,
): { ok: true; value: bigint | null } | { ok: false } {
  if (value === undefined || value === null || value === "") {
    return { ok: true, value: null };
  }
  if (typeof value === "bigint") {
    return { ok: true, value };
  }
  if (typeof value === "number") {
    if (!Number.isSafeInteger(value)) return { ok: false };
    return { ok: true, value: BigInt(value) };
  }
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (!/^-?\d+$/.test(trimmed)) return { ok: false };
    try {
      return { ok: true, value: BigInt(trimmed) };
    } catch {
      return { ok: false };
    }
  }
  return { ok: false };
}

/**
 * Formats a stroop-denominated `bigint` to 2 decimal places using pure BigInt
 * arithmetic, avoiding IEEE-754 precision loss above `Number.MAX_SAFE_INTEGER`.
 */
export function formatExactSettlementAmount(
  amount: bigint,
  asset: AssetType = "USDC",
): string {
  if (
    amount >= BigInt(Number.MIN_SAFE_INTEGER) &&
    amount <= BigInt(Number.MAX_SAFE_INTEGER)
  ) {
    // Delegate ordinary magnitudes to the shared formatter so locale output matches
    // the rest of the web app (avoiding "-0.00" when normalizing zero).
    return formatAmount(amount === 0n ? 0n : amount, asset);
  }

  const negative = amount < 0n;
  const magnitude = negative ? -amount : amount;
  let whole = magnitude / STROOP_DIVISOR_BIGINT;
  const remainder = magnitude % STROOP_DIVISOR_BIGINT;
  let cents = (remainder + HALF_CENT_STROOPS) / CENT_DIVISOR_STROOPS;

  if (cents >= 100n) {
    whole += 1n;
    cents -= 100n;
  }

  const wholeFormatted = whole.toLocaleString("en-US");
  const centsFormatted = cents.toString().padStart(2, "0");
  const isZero = whole === 0n && cents === 0n;
  const sign = negative && !isZero ? "-" : "";

  return `${sign}${wholeFormatted}.${centsFormatted} ${asset}`;
}

/**
 * Formats a signed variance amount (`+20.00 USDC`, `-20.00 USDC`, or `0.00 USDC`).
 */
export function formatSignedSettlementAmount(
  amount: bigint,
  asset: AssetType = "USDC",
): string {
  const zeroFormatted = formatExactSettlementAmount(0n, asset);
  if (amount === 0n) {
    return zeroFormatted;
  }
  const absFormatted = formatExactSettlementAmount(
    amount < 0n ? -amount : amount,
    asset,
  );
  if (absFormatted === zeroFormatted) {
    return zeroFormatted;
  }
  return amount > 0n ? `+${absFormatted}` : `-${absFormatted}`;
}

/**
 * Computes expected vs. actual invoice settlement figures in exact `bigint`
 * stroops, preserving clear pending states prior to listing, funding, or
 * final repayment.
 */
export function computeInvoiceSettlement(
  invoice: InvoiceWithSettlementMetadata | null | undefined,
): InvoiceSettlementResult | null {
  if (!invoice) {
    return null;
  }

  const asset: AssetType = invoice.asset === "XLM" ? "XLM" : "USDC";

  if (typeof invoice.faceValue !== "bigint" || invoice.faceValue <= 0n) {
    return {
      isValid: false,
      error: "Invoice face value must be greater than zero.",
    };
  }

  if (
    !Number.isInteger(invoice.discountBps) ||
    invoice.discountBps < 0 ||
    invoice.discountBps > MAX_BPS
  ) {
    return {
      isValid: false,
      error:
        "Invoice discount rate must be a whole number between 0 and 10,000 bps.",
    };
  }

  if (
    typeof invoice.fundedAmount !== "bigint" ||
    invoice.fundedAmount < 0n ||
    invoice.fundedAmount > invoice.faceValue
  ) {
    return {
      isValid: false,
      error: "Invoice funded amount must be between zero and face value.",
    };
  }

  const parsedRepaid = parseOptionalBigInt(
    invoice.repaidAmount ?? invoice.repaid_amount,
  );
  if (
    !parsedRepaid.ok ||
    (parsedRepaid.value !== null && parsedRepaid.value < 0n)
  ) {
    return {
      isValid: false,
      error: "Invoice repayment amount must be a non-negative integer.",
    };
  }

  const parsedRefund = parseOptionalBigInt(
    invoice.refundAmount ?? invoice.refund_amount,
  );
  if (
    !parsedRefund.ok ||
    (parsedRefund.value !== null && parsedRefund.value < 0n)
  ) {
    return {
      isValid: false,
      error: "Invoice refund amount must be a non-negative integer.",
    };
  }

  const faceValue = invoice.faceValue;
  const discountBps = invoice.discountBps;
  const fundedAmount = invoice.fundedAmount;
  const status = invoice.status;

  // Before listing, a 0 bps placeholder means the discount rate has not yet been agreed.
  const isDiscountAgreed = status !== "Created" || discountBps > 0;
  const expectedAdvance = isDiscountAgreed
    ? fundedValueStroops(faceValue, discountBps)
    : null;
  const expectedDiscount =
    expectedAdvance !== null ? faceValue - expectedAdvance : null;
  const expectedRepayment = faceValue;
  const expectedRefund = 0n;

  const isFunded = fundedAmount > 0n;
  const isPendingFunding = !isFunded && status !== "Defaulted";
  const actualAdvance = isFunded
    ? fundedAmount
    : status === "Defaulted"
      ? 0n
      : null;
  const actualDiscount = isFunded
    ? faceValue - fundedAmount
    : status === "Defaulted"
      ? 0n
      : null;

  const isSettled = status === "Repaid" || status === "Defaulted";
  const isPendingRepayment = !isSettled;

  let actualRepayment: bigint | null = null;
  if (status === "Repaid") {
    actualRepayment = parsedRepaid.value ?? faceValue;
  } else if (status === "Defaulted") {
    actualRepayment = parsedRepaid.value ?? 0n;
  }

  let actualRefund: bigint | null = null;
  if (status === "Repaid") {
    if (parsedRefund.value !== null) {
      actualRefund = parsedRefund.value;
    } else if (actualRepayment !== null && actualRepayment > faceValue) {
      actualRefund = actualRepayment - faceValue;
    } else {
      actualRefund = 0n;
    }
  } else if (status === "Defaulted") {
    actualRefund = parsedRefund.value ?? 0n;
  }

  const discountVariance =
    expectedDiscount !== null && actualDiscount !== null
      ? actualDiscount - expectedDiscount
      : null;
  const advanceVariance =
    expectedAdvance !== null && actualAdvance !== null
      ? actualAdvance - expectedAdvance
      : null;
  const repaymentVariance =
    actualRepayment !== null ? actualRepayment - expectedRepayment : null;
  const refundVariance =
    actualRefund !== null ? actualRefund - expectedRefund : null;

  const expectedProceeds = expectedAdvance;
  const actualProceeds = actualAdvance;
  const proceedsVariance = advanceVariance;

  const formattedFaceValue = formatExactSettlementAmount(faceValue, asset);
  const ratePct = `${(discountBps / 100).toFixed(2)}%`;

  const rows: SettlementComparisonRow[] = [
    {
      key: "faceValue",
      label: "Face Value",
      expected: formattedFaceValue,
      actual: formattedFaceValue,
      variance: formatSignedSettlementAmount(0n, asset),
      state: "locked",
      note: "Locked on-chain at creation",
    },
    {
      key: "discount",
      label: `Discount (${ratePct})`,
      expected:
        expectedDiscount !== null
          ? formatExactSettlementAmount(expectedDiscount, asset)
          : "Pending",
      actual:
        actualDiscount !== null
          ? formatExactSettlementAmount(actualDiscount, asset)
          : "Pending",
      variance:
        discountVariance !== null
          ? formatSignedSettlementAmount(discountVariance, asset)
          : isDiscountAgreed
            ? "Pending funding"
            : "Pending listing",
      state:
        actualDiscount !== null
          ? status === "Defaulted" && !isFunded
            ? "defaulted"
            : "settled"
          : "pending",
      note:
        actualDiscount !== null
          ? discountVariance === 0n
            ? "Matched agreed discount"
            : "Differs from agreed rate"
          : isDiscountAgreed
            ? "Awaiting pool funding"
            : "Awaiting listing rate",
    },
    {
      key: "advance",
      label: "Advance (Proceeds)",
      expected:
        expectedAdvance !== null
          ? formatExactSettlementAmount(expectedAdvance, asset)
          : "Pending",
      actual:
        actualAdvance !== null
          ? formatExactSettlementAmount(actualAdvance, asset)
          : "Pending",
      variance:
        advanceVariance !== null
          ? formatSignedSettlementAmount(advanceVariance, asset)
          : isDiscountAgreed
            ? "Pending funding"
            : "Pending listing",
      state:
        actualAdvance !== null
          ? status === "Defaulted" && !isFunded
            ? "defaulted"
            : "settled"
          : "pending",
      note:
        actualAdvance !== null
          ? advanceVariance === 0n
            ? "Disbursed to issuer"
            : "Advance variance recorded"
          : isDiscountAgreed
            ? "Awaiting pool funding"
            : "Awaiting listing rate",
    },
    {
      key: "repayment",
      label: "Repayment",
      expected: formatExactSettlementAmount(expectedRepayment, asset),
      actual:
        actualRepayment !== null
          ? formatExactSettlementAmount(actualRepayment, asset)
          : "Pending",
      variance:
        repaymentVariance !== null
          ? formatSignedSettlementAmount(repaymentVariance, asset)
          : "Pending repayment",
      state:
        status === "Repaid"
          ? "settled"
          : status === "Defaulted"
            ? "defaulted"
            : "pending",
      note:
        status === "Repaid"
          ? repaymentVariance === 0n
            ? "Repaid in full by buyer"
            : repaymentVariance !== null && repaymentVariance > 0n
              ? "Overpayment received"
              : "Partial repayment shortfall"
          : status === "Defaulted"
            ? "Defaulted past maturity"
            : "Awaiting buyer repayment",
    },
    {
      key: "refund",
      label: "Refund",
      expected: formatExactSettlementAmount(expectedRefund, asset),
      actual:
        actualRefund !== null
          ? formatExactSettlementAmount(actualRefund, asset)
          : "Pending",
      variance:
        refundVariance !== null
          ? formatSignedSettlementAmount(refundVariance, asset)
          : "Pending settlement",
      state:
        actualRefund !== null
          ? status === "Defaulted"
            ? "defaulted"
            : "settled"
          : "pending",
      note:
        actualRefund === null
          ? "Determined on final settlement"
          : actualRefund > 0n
            ? "Excess settlement refunded"
            : "No refund required",
    },
  ];

  let summaryText: string;
  if (!isDiscountAgreed) {
    summaryText =
      "Awaiting listing to agree the discount rate; advance, repayment, and refund remain pending.";
  } else if (isPendingFunding) {
    summaryText = `Agreed ${ratePct} discount implies ${formatExactSettlementAmount(expectedAdvance!, asset)} advance; funding, repayment, and refund remain pending.`;
  } else if (status === "Repaid") {
    const refundSummary =
      actualRefund !== null && actualRefund > 0n
        ? `${formatExactSettlementAmount(actualRefund, asset)} refund issued`
        : "no refund";
    summaryText = `Settled: buyer repaid ${formatExactSettlementAmount(actualRepayment!, asset)} against ${formattedFaceValue} face value; issuer received ${formatExactSettlementAmount(actualAdvance!, asset)} advance after ${formatExactSettlementAmount(actualDiscount!, asset)} discount (${refundSummary}).`;
  } else if (status === "Defaulted") {
    summaryText = `Defaulted: buyer repaid ${formatExactSettlementAmount(actualRepayment!, asset)} of ${formattedFaceValue} expected; issuer received ${formatExactSettlementAmount(actualAdvance!, asset)} advance prior to default.`;
  } else {
    summaryText = `Issuer received ${formatExactSettlementAmount(actualAdvance!, asset)} advance after ${formatExactSettlementAmount(actualDiscount!, asset)} discount; ${formattedFaceValue} buyer repayment and any refund remain pending.`;
  }

  return {
    isValid: true,
    asset,
    status,
    faceValue,
    discountBps,
    isDiscountAgreed,
    isPendingFunding,
    isPendingRepayment,
    isSettled,
    expectedDiscount,
    actualDiscount,
    discountVariance,
    expectedAdvance,
    actualAdvance,
    advanceVariance,
    expectedRepayment,
    actualRepayment,
    repaymentVariance,
    expectedRefund,
    actualRefund,
    refundVariance,
    expectedProceeds,
    actualProceeds,
    proceedsVariance,
    rows,
    summaryText,
  };
}

/**
 * Memoized hook returning the expected vs. actual settlement comparison for an
 * invoice detail view.
 */
export function useInvoiceSettlement(
  invoice: InvoiceWithSettlementMetadata | null | undefined,
): InvoiceSettlementResult | null {
  return useMemo(() => computeInvoiceSettlement(invoice), [invoice]);
}
