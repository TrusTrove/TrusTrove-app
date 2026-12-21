import { describe, it, expect } from "vitest";
import { getExplorerUrl } from "./explorer.js";

describe("getExplorerUrl", () => {
  it("generates correct URL for testnet transaction", () => {
    const url = getExplorerUrl(
      "testnet",
      "transaction",
      "1234567890abcdef"
    );
    expect(url).toBe(
      "https://stellar.expert/explorer/testnet/tx/1234567890abcdef"
    );
  });

  it("generates correct URL for mainnet account", () => {
    const url = getExplorerUrl(
      "mainnet",
      "account",
      "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN7"
    );
    expect(url).toBe(
      "https://stellar.expert/explorer/public/account/GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN7"
    );
  });

  it("generates correct URL for contract with safe encoding", () => {
    const url = getExplorerUrl(
      "futurenet",
      "contract",
      "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"
    );
    expect(url).toBe(
      "https://stellar.expert/explorer/futurenet/contract/CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"
    );
  });

  it("rejects unsupported network names", () => {
    expect(() => getExplorerUrl("moonnet", "account", "GABC...")).toThrow(
      /Unsupported network name/,
    );
  });

  it("rejects empty identifiers", () => {
    expect(() => getExplorerUrl("testnet", "account", "   ")).toThrow(
      /Invalid identifier/,
    );
  });
});
