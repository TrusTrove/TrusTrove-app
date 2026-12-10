import { renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import {
  computeInvoiceSettlement,
  formatExactSettlementAmount,
  formatSignedSettlementAmount,
  useInvoiceSettlement,
  type InvoiceWithSettlementMetadata,
} from "./useInvoiceSettlement";

const ISSUER = "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB";
const BUYER = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5";
const INVOICE_ID =
  "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2";

const nowSecs = 1_735_603_200;

function makeInvoice(
  overrides: Partial<InvoiceWithSettlementMetadata> = {},
): InvoiceWithSettlementMetadata {
  return {
    id: INVOICE_ID,
    issuer: ISSUER,
    buyer: BUYER,
    faceValue: 10_000_000_000n, // 1,000.00 USDC
    asset: "USDC",
    discountBps: 200, // 2.00%
    fundedAmount: 9_800_000_000n, // 980.00 USDC
    dueDate: nowSecs + 30 * 86_400,
    status: "Funded",
    createdAt: nowSecs,
    fundedAt: nowSecs + 100,
    shippedAt: null,
    issuerConfirmed: false,
    buyerConfirmed: false,
    repaidAt: null,
    ...overrides,
  };
}

describe("computeInvoiceSettlement", () => {
  it("returns null for empty invoice inputs", () => {
    expect(computeInvoiceSettlement(null)).toBeNull();
    expect(computeInvoiceSettlement(undefined)).toBeNull();
  });

  it("computes exact expected and actual values for a repaid invoice with no refund", () => {
    const result = computeInvoiceSettlement(
      makeInvoice({
        status: "Repaid",
        repaidAt: nowSecs + 10_000,
      }),
    );

    expect(result).not.toBeNull();
    expect(result?.isValid).toBe(true);
    if (!result || !result.isValid) return;

    expect(result.expectedDiscount).toBe(200_000_000n);
    expect(result.actualDiscount).toBe(200_000_000n);
    expect(result.discountVariance).toBe(0n);

    expect(result.expectedAdvance).toBe(9_800_000_000n);
    expect(result.actualAdvance).toBe(9_800_000_000n);
    expect(result.advanceVariance).toBe(0n);

    expect(result.expectedRepayment).toBe(10_000_000_000n);
    expect(result.actualRepayment).toBe(10_000_000_000n);
    expect(result.repaymentVariance).toBe(0n);

    expect(result.expectedRefund).toBe(0n);
    expect(result.actualRefund).toBe(0n);
    expect(result.refundVariance).toBe(0n);

    expect(result.summaryText).toContain("buyer repaid 1,000.00 USDC");
    expect(result.summaryText).toContain("980.00 USDC advance");
    expect(result.summaryText).toContain("20.00 USDC discount");
    expect(result.summaryText).toContain("no refund");
  });

  it("derives overpayment refund and advance variance when settled amounts differ from expected", () => {
    const result = computeInvoiceSettlement(
      makeInvoice({
        status: "Repaid",
        fundedAmount: 9_500_000_000n, // 950.00 USDC vs 980.00 USDC expected
        repaidAmount: 10_250_000_000n, // 1,025.00 USDC vs 1,000.00 USDC expected
        repaidAt: nowSecs + 10_000,
      }),
    );

    expect(result?.isValid).toBe(true);
    if (!result || !result.isValid) return;

    expect(result.actualDiscount).toBe(500_000_000n);
    expect(result.discountVariance).toBe(300_000_000n);
    expect(result.actualAdvance).toBe(9_500_000_000n);
    expect(result.advanceVariance).toBe(-300_000_000n);
    expect(result.actualRepayment).toBe(10_250_000_000n);
    expect(result.repaymentVariance).toBe(250_000_000n);
    expect(result.actualRefund).toBe(250_000_000n);
    expect(result.refundVariance).toBe(250_000_000n);
    expect(result.summaryText).toContain("25.00 USDC refund issued");
  });

  it("honors an explicit refundAmount when supplied", () => {
    const result = computeInvoiceSettlement(
      makeInvoice({
        status: "Repaid",
        refundAmount: "150000000", // 15.00 USDC
      }),
    );

    expect(result?.isValid).toBe(true);
    if (!result || !result.isValid) return;

    expect(result.actualRefund).toBe(150_000_000n);
    expect(result.refundVariance).toBe(150_000_000n);
  });

  it("marks expected discount/advance and actuals as pending for an unlisted Created invoice", () => {
    const result = computeInvoiceSettlement(
      makeInvoice({
        status: "Created",
        discountBps: 0,
        fundedAmount: 0n,
        fundedAt: null,
      }),
    );

    expect(result?.isValid).toBe(true);
    if (!result || !result.isValid) return;

    expect(result.isDiscountAgreed).toBe(false);
    expect(result.expectedDiscount).toBeNull();
    expect(result.expectedAdvance).toBeNull();
    expect(result.actualDiscount).toBeNull();
    expect(result.actualAdvance).toBeNull();
    expect(result.actualRepayment).toBeNull();
    expect(result.actualRefund).toBeNull();

    const byKey = Object.fromEntries(result.rows.map((r) => [r.key, r]));
    expect(byKey.discount.expected).toBe("Pending");
    expect(byKey.discount.actual).toBe("Pending");
    expect(byKey.advance.expected).toBe("Pending");
    expect(byKey.advance.actual).toBe("Pending");
    expect(byKey.repayment.expected).toBe("1,000.00 USDC");
    expect(byKey.repayment.actual).toBe("Pending");
    expect(byKey.refund.expected).toBe("0.00 USDC");
    expect(byKey.refund.actual).toBe("Pending");
  });

  it("shows expected discount/advance and pending actuals for a Listed invoice", () => {
    const result = computeInvoiceSettlement(
      makeInvoice({
        status: "Listed",
        discountBps: 250,
        fundedAmount: 0n,
        fundedAt: null,
        asset: "XLM",
      }),
    );

    expect(result?.isValid).toBe(true);
    if (!result || !result.isValid) return;

    expect(result.isDiscountAgreed).toBe(true);
    expect(result.expectedDiscount).toBe(250_000_000n);
    expect(result.expectedAdvance).toBe(9_750_000_000n);
    expect(result.actualAdvance).toBeNull();
    expect(result.actualRepayment).toBeNull();
    expect(result.actualRefund).toBeNull();

    const byKey = Object.fromEntries(result.rows.map((r) => [r.key, r]));
    expect(byKey.discount.expected).toBe("25.00 XLM");
    expect(byKey.advance.expected).toBe("975.00 XLM");
    expect(byKey.advance.actual).toBe("Pending");
    expect(byKey.repayment.actual).toBe("Pending");
    expect(byKey.refund.actual).toBe("Pending");
  });

  it("handles a Defaulted invoice with zero repayment and recorded advance", () => {
    const result = computeInvoiceSettlement(
      makeInvoice({
        status: "Defaulted",
        defaultedAt: nowSecs + 40 * 86_400,
      }),
    );

    expect(result?.isValid).toBe(true);
    if (!result || !result.isValid) return;

    expect(result.actualAdvance).toBe(9_800_000_000n);
    expect(result.actualRepayment).toBe(0n);
    expect(result.repaymentVariance).toBe(-10_000_000_000n);
    expect(result.actualRefund).toBe(0n);
    expect(result.rows.find((r) => r.key === "repayment")?.state).toBe(
      "defaulted",
    );
  });

  it("maintains exact bigint arithmetic above Number.MAX_SAFE_INTEGER stroops", () => {
    const largeFace = 2n ** 53n + 3n; // 9,007,199,254,740,995 stroops
    const result = computeInvoiceSettlement(
      makeInvoice({
        status: "Listed",
        faceValue: largeFace,
        discountBps: 1,
        fundedAmount: 0n,
      }),
    );

    expect(result?.isValid).toBe(true);
    if (!result || !result.isValid) return;

    // ceil(9007199254740995 / 10000) = 900719925475 stroops fee
    expect(result.expectedDiscount).toBe(900_719_925_475n);
    expect(result.expectedAdvance).toBe(9_006_298_534_815_520n);
    expect(result.expectedDiscount! + result.expectedAdvance!).toBe(largeFace);
    expect(formatExactSettlementAmount(largeFace, "USDC")).toBe(
      "900,719,925.47 USDC",
    );
    expect(formatSignedSettlementAmount(-900_719_925_475n, "USDC")).toBe(
      "-90,071.99 USDC",
    );
    expect(formatSignedSettlementAmount(0n, "USDC")).toBe("0.00 USDC");
    expect(formatSignedSettlementAmount(-1n, "USDC")).toBe("0.00 USDC");
    expect(formatSignedSettlementAmount(1n, "USDC")).toBe("0.00 USDC");
  });

  it("rejects invalid invoice financial boundaries safely", () => {
    const zeroFace = computeInvoiceSettlement(makeInvoice({ faceValue: 0n }));
    expect(zeroFace).toEqual({
      isValid: false,
      error: "Invoice face value must be greater than zero.",
    });

    const badBps = computeInvoiceSettlement(
      makeInvoice({ discountBps: 10_001 }),
    );
    expect(badBps).toEqual({
      isValid: false,
      error:
        "Invoice discount rate must be a whole number between 0 and 10,000 bps.",
    });

    const fractionalBps = computeInvoiceSettlement(
      makeInvoice({ discountBps: 12.5 }),
    );
    expect(fractionalBps?.isValid).toBe(false);

    const overFunded = computeInvoiceSettlement(
      makeInvoice({ fundedAmount: 20_000_000_000n }),
    );
    expect(overFunded).toEqual({
      isValid: false,
      error: "Invoice funded amount must be between zero and face value.",
    });

    const badRepaid = computeInvoiceSettlement(
      makeInvoice({ repaidAmount: "-100" }),
    );
    expect(badRepaid).toEqual({
      isValid: false,
      error: "Invoice repayment amount must be a non-negative integer.",
    });

    const badRefund = computeInvoiceSettlement(
      makeInvoice({ refundAmount: "not-a-number" }),
    );
    expect(badRefund).toEqual({
      isValid: false,
      error: "Invoice refund amount must be a non-negative integer.",
    });
  });
});

describe("useInvoiceSettlement", () => {
  it("memoizes settlement output for a stable invoice reference", () => {
    const invoice = makeInvoice({ status: "Repaid" });
    const { result, rerender } = renderHook(
      ({ inv }) => useInvoiceSettlement(inv),
      { initialProps: { inv: invoice } },
    );

    const first = result.current;
    rerender({ inv: invoice });
    expect(result.current).toBe(first);
  });
});
