import { describe, expect, it } from "vitest";
import { displayAssetTypeForCode, toFundingAssetOptions } from "@/lib/assets";

const CONTRACT_A = "CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABSC4";
const CONTRACT_B = "CBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBSC4";

describe("toFundingAssetOptions", () => {
  it("maps contract-backed assets to picker options", () => {
    const options = toFundingAssetOptions([
      { contractId: CONTRACT_A, code: "USDC", decimals: 7 },
      { contractId: CONTRACT_B, code: "EURC", decimals: 7 },
    ]);

    expect(options).toEqual([
      { value: CONTRACT_A, label: "USDC", code: "USDC" },
      { value: CONTRACT_B, label: "EURC", code: "EURC" },
    ]);
  });

  it("skips entries without a contract address and deduplicates repeats", () => {
    const options = toFundingAssetOptions([
      { contractId: "", code: "USDC", decimals: 7 },
      { contractId: CONTRACT_A, code: "USDC", decimals: 7 },
      { contractId: CONTRACT_A, code: "USDC-duplicate", decimals: 7 },
    ]);

    // Exactly one option per contract address: the picker mirrors the
    // contract's supported-asset set, not the metadata read's row count.
    expect(options).toEqual([
      { value: CONTRACT_A, label: "USDC", code: "USDC" },
    ]);
  });

  it("falls back to a placeholder code when metadata reports none", () => {
    const options = toFundingAssetOptions([
      { contractId: CONTRACT_A, code: "", decimals: 7 },
    ]);

    expect(options[0].label).toBe("ASSET");
    expect(options[0].code).toBe("ASSET");
  });
});

describe("displayAssetTypeForCode", () => {
  it("keeps XLM as the native display type and defaults others to USDC", () => {
    expect(displayAssetTypeForCode("XLM")).toBe("XLM");
    expect(displayAssetTypeForCode("USDC")).toBe("USDC");
    expect(displayAssetTypeForCode("EURC")).toBe("USDC");
    expect(displayAssetTypeForCode(undefined)).toBe("USDC");
  });
});
