import { afterEach, describe, expect, it, vi } from "vitest";
import {
  evaluateInvoiceEligibility,
  getMaxListingRiskScoreBps,
} from "./invoiceEligibility";

const NOW = 1_800_000_000;
const base = {
  faceValue: 10_000_000_000n,
  discountBps: 500,
  dueDate: NOW + 86_400,
  riskScoreBps: 1_500 as number | null,
  attestationAgentId: null as string | null,
};
const roomyPool = {
  availableLiquidity: 10_000_000_000n,
  utilizationRateBps: 1000,
};

describe("evaluateInvoiceEligibility", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("passes every check for an attested, unexpired, fundable invoice", () => {
    const result = evaluateInvoiceEligibility({
      invoice: base,
      action: "fund",
      poolStats: roomyPool,
      maxListingRiskScoreBps: 3_000,
      nowSecs: NOW,
    });
    expect(result.blocked).toBe(false);
    expect(result.items.map((i) => i.code)).toEqual([
      "attested",
      "risk-limit",
      "pool-capacity",
      "not-expired",
    ]);
  });

  it("reports a missing attestation", () => {
    const result = evaluateInvoiceEligibility({
      invoice: { ...base, riskScoreBps: null },
      action: "list",
      nowSecs: NOW,
    });
    expect(result.blocked).toBe(true);
    expect(result.reasons.map((r) => r.code)).toEqual(["attested"]);
    expect(result.reasons[0].detail).toMatch(/no Underwrite attestation/);
  });

  it("treats an attestation agent as attested", () => {
    const result = evaluateInvoiceEligibility({
      invoice: { ...base, riskScoreBps: null, attestationAgentId: "agent-1" },
      action: "list",
      nowSecs: NOW,
    });
    expect(result.blocked).toBe(false);
  });

  it("reports a risk score above the listing limit", () => {
    const result = evaluateInvoiceEligibility({
      invoice: { ...base, riskScoreBps: 6_000 },
      action: "list",
      maxListingRiskScoreBps: 5_000,
      nowSecs: NOW,
    });
    expect(result.reasons.map((r) => r.code)).toEqual(["risk-limit"]);
    expect(result.reasons[0].detail).toContain("6000");
  });

  it("allows a risk score exactly at the limit and skips the check when the limit is unknown", () => {
    const atLimit = evaluateInvoiceEligibility({
      invoice: base,
      action: "list",
      maxListingRiskScoreBps: 1_500,
      nowSecs: NOW,
    });
    expect(atLimit.blocked).toBe(false);
    const unknown = evaluateInvoiceEligibility({
      invoice: { ...base, riskScoreBps: 9_999 },
      action: "list",
      nowSecs: NOW,
    });
    expect(unknown.items.some((i) => i.code === "risk-limit")).toBe(false);
  });

  it("reports insufficient and unavailable pool capacity, only for funding", () => {
    const limited = evaluateInvoiceEligibility({
      invoice: base,
      action: "fund",
      poolStats: { availableLiquidity: 1n, utilizationRateBps: 100 },
      nowSecs: NOW,
    });
    expect(limited.reasons.map((r) => r.code)).toEqual(["pool-capacity"]);
    expect(limited.reasons[0].detail).toMatch(/below the amount/);

    const unavailable = evaluateInvoiceEligibility({
      invoice: base,
      action: "fund",
      poolStats: null,
      nowSecs: NOW,
    });
    expect(unavailable.reasons[0].detail).toMatch(/no free liquidity/);

    const listing = evaluateInvoiceEligibility({
      invoice: base,
      action: "list",
      poolStats: null,
      nowSecs: NOW,
    });
    expect(listing.items.some((i) => i.code === "pool-capacity")).toBe(false);
  });

  it("reports an expired invoice", () => {
    const result = evaluateInvoiceEligibility({
      invoice: { ...base, dueDate: NOW - 1 },
      action: "list",
      nowSecs: NOW,
    });
    expect(result.reasons.map((r) => r.code)).toEqual(["not-expired"]);
  });

  it("reports several reasons together, in checklist order", () => {
    const result = evaluateInvoiceEligibility({
      invoice: { ...base, riskScoreBps: null, dueDate: NOW - 5 },
      action: "list",
      nowSecs: NOW,
    });
    expect(result.reasons.map((r) => r.code)).toEqual([
      "attested",
      "not-expired",
    ]);
  });
});

describe("getMaxListingRiskScoreBps", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("reads a valid integer and rejects bad values", () => {
    vi.stubEnv("NEXT_PUBLIC_MAX_LISTING_RISK_SCORE_BPS", "4000");
    expect(getMaxListingRiskScoreBps()).toBe(4000);
    vi.stubEnv("NEXT_PUBLIC_MAX_LISTING_RISK_SCORE_BPS", "abc");
    expect(getMaxListingRiskScoreBps()).toBeNull();
    vi.stubEnv("NEXT_PUBLIC_MAX_LISTING_RISK_SCORE_BPS", "-1");
    expect(getMaxListingRiskScoreBps()).toBeNull();
    vi.stubEnv("NEXT_PUBLIC_MAX_LISTING_RISK_SCORE_BPS", "");
    expect(getMaxListingRiskScoreBps()).toBeNull();
  });
});
