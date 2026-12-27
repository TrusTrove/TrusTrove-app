import {
  Address,
  nativeToScVal,
  scValToNative,
  xdr,
} from "@stellar/stellar-sdk";
import { BaseContractClient } from "../base.js";
import { AssetMetadata, LPPosition, PoolStats } from "../types/index.js";
import { parsePoolStats, parseLPPosition } from "../types/schemas.js";

export class PoolClient extends BaseContractClient {
  /**
   * Initializes the pool contract with its admin address.
   * Side effect: stores the admin address on-chain. Can only be called once — a second call panics.
   * @param adminAddress - The Stellar address to set as the pool contract admin
   * @param signerPublicKey - The public key that must sign the transaction. Must be the deployer/admin
   * @returns The transaction hash
   * @throws Error if the contract is already initialized, simulation fails, or transaction submission fails
   */
  async initialize(
    adminAddress: string,
    signerPublicKey: string,
  ): Promise<string> {
    const args = [new Address(adminAddress).toScVal()];
    return this.writeContract("initialize", args, signerPublicKey);
  }

  /**
   * Deposits USDC into the pool and issues LP shares.
   * Side effect: transfers `usdcAmount` USDC from `lp` to the pool and credits the LP with shares.
   * `lp.require_auth()` is enforced on-chain.
   * @param lp - The public key of the liquidity provider depositing USDC
   * @param usdcAmount - The USDC amount to deposit in stroops (1 USDC = 10,000,000 stroops)
   * @param signerPublicKey - The public key that must sign the transaction. Must match `lp`
   * @returns The transaction hash
   * @throws Error if simulation fails or transaction submission fails
   */
  async deposit(
    lp: string,
    usdcAmount: bigint,
    signerPublicKey: string,
  ): Promise<string> {
    const args = [
      new Address(lp).toScVal(),
      nativeToScVal(usdcAmount, { type: "u128" }),
    ];
    return this.writeContract("deposit", args, signerPublicKey);
  }

  /**
   * Withdraws liquidity shares from the pool.
   * @param lp - The public key of the liquidity provider
   * @param shares - Number of shares to withdraw
   * @param signerPublicKey - The public key that must sign the transaction
   * @returns The transaction hash
   * @throws Error if simulation fails or transaction submission fails
   */
  async withdraw(
    lp: string,
    shares: bigint,
    signerPublicKey: string,
  ): Promise<string> {
    const args = [
      new Address(lp).toScVal(),
      nativeToScVal(shares, { type: "u128" }),
    ];
    return this.writeContract("withdraw", args, signerPublicKey);
  }

  /**
   * Funds an invoice from the pool liquidity.
   * @param invoiceIdHex - The hexadecimal ID of the invoice to fund
   * @param signerPublicKey - The public key that must sign the transaction
   * @returns True if funding succeeded
   * @throws Error if simulation fails or transaction submission fails
   */
  async fundInvoice(
    invoiceIdHex: string,
    signerPublicKey: string,
  ): Promise<boolean> {
    const args = [xdr.ScVal.scvBytes(Buffer.from(invoiceIdHex, "hex"))];
    return this.writeContract("fund_invoice", args, signerPublicKey).then(
      () => true,
    );
  }

  /**
   * Records repayment received for a funded invoice.
   * @param invoiceIdHex - The hexadecimal ID of the invoice
   * @param amount - The repayment amount received (in stroops)
   * @param signerPublicKey - The public key that must sign the transaction
   * @returns True if repayment was recorded successfully
   * @throws Error if simulation fails or transaction submission fails
   */
  async receiveRepayment(
    invoiceIdHex: string,
    amount: bigint,
    signerPublicKey: string,
  ): Promise<boolean> {
    const args = [
      xdr.ScVal.scvBytes(Buffer.from(invoiceIdHex, "hex")),
      nativeToScVal(amount, { type: "u128" }),
    ];
    return this.writeContract("receive_repayment", args, signerPublicKey).then(
      () => true,
    );
  }

  /**
   * Applies an invoice default to the pool.
   * Side effect: recovers any locked escrow funds and reduces total deposits by the
   * funded amount, so the principal loss is shared across all LP shares.
   *
   * Normally invoked internally by `invoice_contract.trigger_default()`. It is exposed
   * here for tooling and testing parity with `EscrowClient.handleDefault()`.
   * @param invoiceIdHex - The hexadecimal ID of the defaulting invoice
   * @param signerPublicKey - The public key that must sign the transaction
   * @returns True if the default was handled successfully
   * @throws Error if simulation fails or transaction submission fails
   */
  async handleDefault(
    invoiceIdHex: string,
    signerPublicKey: string,
  ): Promise<boolean> {
    const args = [xdr.ScVal.scvBytes(Buffer.from(invoiceIdHex, "hex"))];
    return this.writeContract("handle_default", args, signerPublicKey).then(
      () => true,
    );
  }

  /**
   * Retrieves pool statistics (read-only, no on-chain auth required).
   * @param signerPublicKey - The public key for RPC account lookup
   * @returns Pool statistics including TVL, utilization, and APY
   * @throws Error if simulation fails
   */
  async getStats(signerPublicKey: string): Promise<PoolStats> {
    const args: xdr.ScVal[] = [];
    return this.readContract("get_stats", args, signerPublicKey, (val) =>
      parsePoolStats(scValToNative(val)),
    );
  }

  /**
   * Retrieves the current liquidity position for an LP address (read-only, no on-chain auth required).
   * Returns a zero-value position if the LP has no shares — does not panic.
   * @param lp - The public key of the liquidity provider
   * @param signerPublicKey - The public key for RPC account lookup
   * @returns The LP position including shares, USDC value, yield earned, and deposit count
   * @throws Error if simulation fails or the return value cannot be parsed
   */
  async getLPPosition(
    lp: string,
    signerPublicKey: string,
  ): Promise<LPPosition> {
    const args = [new Address(lp).toScVal()];
    return this.readContract("get_lp_position", args, signerPublicKey, (val) =>
      parseLPPosition(scValToNative(val)),
    );
  }

  /**
   * Gets the current pool utilization rate (read-only).
   * @param signerPublicKey - The public key for RPC account lookup
   * @returns Utilization rate in basis points, passed through exactly as the
   * contract's `u32` reports it (`total_funded / total_deposits × 10_000`, so 5000
   * is 50% and 10000 is 100%). Same unit as {@link getStats}'s
   * `utilizationRateBps`; divide by 100 for a percentage. Returns 0 when the pool
   * has no deposits.
   * @throws Error if simulation fails
   */
  async getUtilizationRate(signerPublicKey: string): Promise<number> {
    const args: xdr.ScVal[] = [];
    return this.readContract(
      "get_utilization_rate",
      args,
      signerPublicKey,
      (val) => Number(scValToNative(val) || 0),
    );
  }

  /**
   * Lists the funding assets the pool contract currently supports
   * (read-only). Mirrors the contract's `get_supported_assets`, whose entries
   * are the SAC token contract addresses added through `add_supported_asset`.
   *
   * @param signerPublicKey - The public key used to simulate the read call.
   * @returns The supported funding assets' contract addresses, or an empty
   *   array when the contract reports none.
   * @throws If the simulation fails or the return value cannot be parsed.
   */
  async getSupportedAssets(signerPublicKey: string): Promise<string[]> {
    const args: xdr.ScVal[] = [];
    return this.readContract(
      "get_supported_assets",
      args,
      signerPublicKey,
      (val) => {
        const native = scValToNative(val);
        if (!Array.isArray(native)) return [];
        return native.map((entry) => String(entry));
      },
    );
  }

  /**
   * Reads one supported funding asset's metadata from the pool contract
   * (read-only). Mirrors the contract's `get_asset_metadata`.
   *
   * @param assetContractId - The funding asset's SAC token contract address (C... strkey).
   * @param signerPublicKey - The public key used to simulate the read call.
   * @returns The asset's {@link AssetMetadata}: contract address, code, and decimals.
   * @throws If the address is invalid, the simulation fails, or the return
   *   value cannot be parsed.
   */
  async getAssetMetadata(
    assetContractId: string,
    signerPublicKey: string,
  ): Promise<AssetMetadata> {
    const args = [new Address(assetContractId).toScVal()];
    return this.readContract(
      "get_asset_metadata",
      args,
      signerPublicKey,
      (val) => {
        const native = scValToNative(val);
        const record =
          native && typeof native === "object"
            ? (native as Record<string, unknown>)
            : {};
        const rawCode = record.code ?? record.symbol;
        const code = typeof rawCode === "string" && rawCode ? rawCode : "ASSET";
        const rawDecimals = Number(record.decimals ?? 7);
        const decimals =
          Number.isFinite(rawDecimals) && rawDecimals >= 0
            ? Math.trunc(rawDecimals)
            : 7;
        return { contractId: assetContractId, code, decimals };
      },
    );
  }
}
