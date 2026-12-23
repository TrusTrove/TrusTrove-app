import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@trusttrove/sdk", async (importOriginal) => {
  const sdk = await importOriginal<typeof import("@trusttrove/sdk")>();
  return {
    ...sdk,
    configureSDK: () => {},
    getConfig: () => ({
      sorobanRpcUrl: "https://soroban-testnet.stellar.org",
      networkPassphrase: "Test SDF Network ; September 2015",
      contractIds: { pool: "CBDEFAULTPOOL" },
      usdc: { issuer: "GBISSUER", assetCode: "USDC" },
    }),
  };
});

import { Command } from "commander";
import {
  formatSharePrice,
  formatUtilization,
  poolStatsCommand,
  registerPoolStatsCommand,
} from "../src/commands/pool-stats.js";

const POOL = "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS";
const KEY = "GACR43ILX6H4PGAOO5QKSZLU4ZJMGT3E66EAUDPLM5J6YTP4Y3PSHWGB";

const makeStats = (overrides: Record<string, unknown> = {}) => ({
  totalDeposits: 1_000_000_000_000n,
  totalFunded: 250_000_000_000n,
  availableLiquidity: 750_000_000_000n,
  utilizationRateBps: 2500,
  totalYieldDistributed: 0n,
  activeInvoiceCount: 4,
  totalShares: 800_000_000_000n,
  ...overrides,
});

describe("pool stats", () => {
  let logSpy: ReturnType<typeof vi.spyOn>;
  let errorSpy: ReturnType<typeof vi.spyOn>;
  let originalExitCode: typeof process.exitCode;
  const stdout = () => logSpy.mock.calls.map((c) => String(c[0])).join("\n");

  beforeEach(() => {
    logSpy = vi.spyOn(console, "log").mockImplementation(() => {});
    errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    originalExitCode = process.exitCode;
    process.exitCode = undefined;
  });
  afterEach(() => {
    vi.restoreAllMocks();
    process.exitCode = originalExitCode;
  });

  it("prints deposits, active funding, liquidity, share price and utilization with labels", async () => {
    const getStats = vi.fn().mockResolvedValue(makeStats());
    await poolStatsCommand(
      { publicKey: KEY, poolContractId: POOL, network: "testnet" },
      { createClient: () => ({ getStats }) },
    );
    const out = stdout();
    expect(getStats).toHaveBeenCalledWith(KEY);
    expect(out).toContain("testnet");
    expect(out).toContain(`Pool contract: ${POOL}`);
    expect(out).toContain("Total deposits: 100000.00 USDC");
    expect(out).toContain("Active funding: 25000.00 USDC (4 invoices)");
    expect(out).toContain("Available liquidity: 75000.00 USDC");
    expect(out).toContain("Share price: 1.2500 USDC/share");
    expect(out).toContain("Utilization: 25.00%");
    expect(process.exitCode).toBeUndefined();
  });

  it("shows n/a for share price in an empty pool", async () => {
    const getStats = vi
      .fn()
      .mockResolvedValue(
        makeStats({
          totalDeposits: 0n,
          totalFunded: 0n,
          availableLiquidity: 0n,
          utilizationRateBps: 0,
          activeInvoiceCount: 0,
          totalShares: 0n,
        }),
      );
    await poolStatsCommand(
      { publicKey: KEY, poolContractId: POOL, network: "testnet" },
      { createClient: () => ({ getStats }) },
    );
    expect(stdout()).toContain("Share price: n/a USDC/share");
    expect(stdout()).toContain("Utilization: 0.00%");
  });

  it("fails with a usage error when no public key is given", async () => {
    const saved = process.env.TRUSTTROVE_PUBLIC_KEY;
    delete process.env.TRUSTTROVE_PUBLIC_KEY;
    const getStats = vi.fn();
    await poolStatsCommand(
      { poolContractId: POOL },
      { createClient: () => ({ getStats }) },
    );
    expect(getStats).not.toHaveBeenCalled();
    expect(errorSpy.mock.calls.map((c) => String(c[0])).join("\n")).toContain(
      "public key",
    );
    expect(process.exitCode).toBeTruthy();
    if (saved !== undefined) process.env.TRUSTTROVE_PUBLIC_KEY = saved;
  });

  it("reports an RPC failure without printing stats", async () => {
    const getStats = vi.fn().mockRejectedValue(new Error("rpc down"));
    await poolStatsCommand(
      { publicKey: KEY, poolContractId: POOL, network: "testnet" },
      { createClient: () => ({ getStats }) },
    );
    expect(errorSpy.mock.calls.map((c) => String(c[0])).join("\n")).toContain(
      "rpc down",
    );
    expect(stdout()).not.toContain("Total deposits");
    expect(process.exitCode).toBeTruthy();
  });

  it("formats share price and utilization", () => {
    expect(
      formatSharePrice({
        totalDeposits: 10_000_000n,
        totalShares: 10_000_000n,
      }),
    ).toBe("1.0000");
    expect(formatSharePrice({ totalDeposits: 1n, totalShares: 0n })).toBe(
      "n/a",
    );
    expect(formatUtilization(1234)).toBe("12.34%");
  });

  it("registers `pool stats`", () => {
    const program = new Command();
    registerPoolStatsCommand(program);
    const pool = program.commands.find((c) => c.name() === "pool");
    expect(pool?.commands.map((c) => c.name())).toContain("stats");
  });
});
