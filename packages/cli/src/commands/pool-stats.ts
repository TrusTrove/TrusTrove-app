import { Command } from "commander";
import { PoolClient, getConfig, toUsdc, type PoolStats } from "@trusttrove/sdk";
import { reportError, rpcError, usageError } from "../errors.js";
import { formatNetworkHeader, resolveNetwork } from "../network.js";
import { resolvePoolContractId } from "./check-pool-balance.js";

export interface PoolStatsOptions {
  publicKey?: string;
  poolContractId?: string;
  /** `testnet` or `mainnet`; defaults to the environment/SDK config. */
  network?: string;
  /** Custom Soroban RPC endpoint. */
  rpcUrl?: string;
  /** Emit structured errors as JSON on stderr. */
  json?: boolean;
}

export interface PoolStatsDependencies {
  /** Overridable for tests; defaults to the SDK's `PoolClient`. */
  createClient?: (contractId: string) => Pick<PoolClient, "getStats">;
}

const SHARE_PRICE_SCALE = 10_000_000n;

/**
 * Share price in asset units per share, rendered to four decimals. The pool
 * reports total deposits and total shares in the same 7-decimal unit, so the
 * ratio is `totalDeposits / totalShares`. With no shares issued there is no
 * price yet, so `n/a` is shown instead of dividing by zero.
 */
export function formatSharePrice(
  stats: Pick<PoolStats, "totalDeposits" | "totalShares">,
): string {
  if (stats.totalShares <= 0n) {
    return "n/a";
  }
  const scaled = (stats.totalDeposits * SHARE_PRICE_SCALE) / stats.totalShares;
  const whole = scaled / SHARE_PRICE_SCALE;
  const fraction = (scaled % SHARE_PRICE_SCALE)
    .toString()
    .padStart(7, "0")
    .slice(0, 4);
  return `${whole.toString()}.${fraction}`;
}

/** Utilization as a percentage string from basis points (e.g. 2550 -> 25.50%). */
export function formatUtilization(bps: number): string {
  return `${(bps / 100).toFixed(2)}%`;
}

/** Renders the labelled lines `pool stats` prints below the network header. */
export function formatPoolStats(
  stats: PoolStats,
  assetCode: string,
  poolContractId: string,
): string[] {
  return [
    `Pool contract: ${poolContractId}`,
    `Total deposits: ${toUsdc(stats.totalDeposits)} ${assetCode}`,
    `Active funding: ${toUsdc(stats.totalFunded)} ${assetCode} (${stats.activeInvoiceCount} invoices)`,
    `Available liquidity: ${toUsdc(stats.availableLiquidity)} ${assetCode}`,
    `Share price: ${formatSharePrice(stats)} ${assetCode}/share`,
    `Utilization: ${formatUtilization(stats.utilizationRateBps)}`,
  ];
}

export async function poolStatsCommand(
  options: PoolStatsOptions = {},
  deps: PoolStatsDependencies = {},
): Promise<void> {
  try {
    const publicKey = options.publicKey ?? process.env.TRUSTTROVE_PUBLIC_KEY;
    if (!publicKey) {
      throw usageError(
        "Missing public key. Provide --public-key or set TRUSTTROVE_PUBLIC_KEY.",
      );
    }
    const poolContractId = resolvePoolContractId(options);
    const network = resolveNetwork({
      network: options.network,
      rpcUrl: options.rpcUrl ?? process.env.TRUSTTROVE_RPC_URL,
    });
    const assetCode = getConfig().usdc?.assetCode || "USDC";

    console.log(formatNetworkHeader(network));
    const client = (deps.createClient ?? ((id) => new PoolClient(id)))(
      poolContractId,
    );
    let stats: PoolStats;
    try {
      stats = await client.getStats(publicKey);
    } catch (error) {
      const message = error instanceof Error ? error.message : "unknown error";
      throw rpcError(`Failed to fetch pool stats: ${message}`);
    }
    for (const line of formatPoolStats(stats, assetCode, poolContractId)) {
      console.log(line);
    }
  } catch (error) {
    reportError(error, { json: options.json });
  }
}

/** Registers `trusttrove pool stats` on the CLI's command router. */
export function registerPoolStatsCommand(program: Command): Command {
  const pool = program.command("pool").description("Read-only pool commands");
  pool
    .command("stats")
    .description(
      "Print pool deposits, active funding, available liquidity, share price and utilization",
    )
    .option("--public-key <key>", "public key for the read-only simulation")
    .option("--pool-contract-id <id>", "override the pool contract ID")
    .option("--network <network>", "Stellar network: testnet or mainnet")
    .option(
      "--rpc-url <url>",
      "custom Soroban RPC endpoint (or set TRUSTTROVE_RPC_URL)",
    )
    .option("--json", "emit structured errors as JSON on stderr")
    .action(async (options: PoolStatsOptions) => {
      await poolStatsCommand(options);
    });
  return pool;
}
