import { describe, expect, it } from "vitest";
import { computeSettlement, formatExactAmount } from "./invoiceSettlement";

const base = {
  faceValue: 1_000_000_000n, // 100.00
  fundedAmount: 950_000_000n, // 95.00
  discountBps: 500,
};

describe("formatExactAmount", () => {
  it("formats stroops without floating point error", () => {
    expect(formatExactAmount(1_000_000_000n)).toBe("100.00 USDC");
    expect(formatExactAmount(12_345_678n, "XLM")).toBe("1.2345678 XLM");
    expect(formatExactAmount(90_071_992_547_409_930_000_001n)).toBe(
      "9,007,199,254,740,993.0000001 USDC",
    );
    expect(formatExactAmount(0n)).toBe("0.00 USDC");
  });
});

describe("computeSettlement", () => {
  it("shows settled advance and discount that add up to the face value", () => {
    const s = computeSettlement({ ...base, status: "Active" });
    expect(s.advance).toMatchObject({ amount: 950_000_000n, state: "settled" });
    expect(s.discount).toMatchObject({ amount: 50_000_000n, state: "settled" });
    expect(s.advance.amount! + s.discount.amount!).toBe(s.faceValue);
    expect(s.repayment).toMatchObject({
      amount: base.faceValue,
      state: "pending",
    });
    expect(s.repayment.note).toMatch(/pending repayment/i);
    expect(s.refund).toMatchObject({ amount: null, state: "pending" });
  });

  it("marks repayment settled and records no refund once repaid", () => {
    const s = computeSettlement({ ...base, status: "Repaid" });
    expect(s.repayment).toMatchObject({
      amount: base.faceValue,
      state: "settled",
    });
    expect(s.refund).toMatchObject({ amount: 0n, state: "none" });
  });

  it("reports a defaulted invoice as not repaid", () => {
    const s = computeSettlement({ ...base, status: "Defaulted" });
    expect(s.repayment).toMatchObject({ amount: null, state: "none" });
    expect(s.refund.state).toBe("none");
  });

  it("derives pending expected values from the agreed discount before funding", () => {
    const s = computeSettlement({
      faceValue: 1_000_000_001n,
      fundedAmount: 0n,
      discountBps: 500,
      status: "Listed",
    });
    expect(s.discount).toMatchObject({ amount: 50_000_000n, state: "pending" });
    expect(s.advance).toMatchObject({ amount: 950_000_001n, state: "pending" });
    expect(s.advance.amount! + s.discount.amount!).toBe(s.faceValue);
    expect(s.advance.note).toMatch(/pending funding/i);
  });

  it("clamps an out-of-range discount instead of producing a negative advance", () => {
    const s = computeSettlement({
      faceValue: 1_000n,
      fundedAmount: 0n,
      discountBps: 99_999,
      status: "Created",
    });
    expect(s.discount.amount).toBe(1_000n);
    expect(s.advance.amount).toBe(0n);
  });
});
