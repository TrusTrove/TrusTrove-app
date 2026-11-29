/**
 * Chain/network settings read from `NEXT_PUBLIC_*` env vars.
 *
 * Every read is a literal `process.env.NEXT_PUBLIC_X` member access in app
 * code, which is the only form Next.js statically inlines into the client
 * bundle. The SDK package reads the same variables with optional chaining
 * (`process.env?.X`) from a separately compiled module, which is not inlined,
 * so the web app must hand these values to the SDK itself (see `sdkConfig.ts`)
 * and use this module for anything that must agree with the SDK (e.g. the
 * USDC issuer shown in `ASSET_INFO`).
 *
 * This module has no imports so it is safe to load from any module graph.
 */

/** Testnet USDC issuer used when `NEXT_PUBLIC_USDC_ISSUER` is not set. */
export const DEFAULT_USDC_ISSUER =
  "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5";

/** Resolved USDC issuer: `NEXT_PUBLIC_USDC_ISSUER`, else the testnet default. */
export const USDC_ISSUER =
  process.env.NEXT_PUBLIC_USDC_ISSUER || DEFAULT_USDC_ISSUER;

/** Default USDC asset code used when `NEXT_PUBLIC_USDC_ASSET_CODE` is not set. */
export const DEFAULT_USDC_ASSET_CODE = "USDC";

/** Resolved USDC asset code: `NEXT_PUBLIC_USDC_ASSET_CODE`, else `"USDC"`. */
export const USDC_ASSET_CODE =
  process.env.NEXT_PUBLIC_USDC_ASSET_CODE || DEFAULT_USDC_ASSET_CODE;

/** Raw (possibly undefined) network settings, inlined by Next.js at build time. */
export const DEFAULT_USDC_ISSUER = Object.freeze(
  "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
);

export const SOROBAN_RPC_URL = Object.freeze(
  process.env.NEXT_PUBLIC_SOROBAN_RPC_URL ||
    "https://soroban-testnet.stellar.org",
);

export const NETWORK_PASSPHRASE = Object.freeze(
  process.env.NEXT_PUBLIC_NETWORK_PASSPHRASE ||
    "Test SDF Network ; September 2015",
);

export function readNetworkEnv() {
  return Object.freeze({
    horizonUrl: process.env.NEXT_PUBLIC_HORIZON_URL || undefined,
    sorobanRpcUrl: process.env.NEXT_PUBLIC_SOROBAN_RPC_URL || undefined,
    networkPassphrase: process.env.NEXT_PUBLIC_NETWORK_PASSPHRASE || undefined,
    contractIds: Object.freeze({
      registry: process.env.NEXT_PUBLIC_REGISTRY_CONTRACT_ID || undefined,
      invoice: process.env.NEXT_PUBLIC_INVOICE_CONTRACT_ID || undefined,
      pool: process.env.NEXT_PUBLIC_POOL_CONTRACT_ID || undefined,
      escrow: process.env.NEXT_PUBLIC_ESCROW_CONTRACT_ID || undefined,
      agentRegistry:
        process.env.NEXT_PUBLIC_AGENT_REGISTRY_CONTRACT_ID || undefined,
    }),
    usdcAssetCode: process.env.NEXT_PUBLIC_USDC_ASSET_CODE || undefined,
  });
}

export interface ContractIdsConfig {
  readonly registry: string;
  readonly invoice: string;
  readonly pool: string;
  readonly escrow: string;
  readonly agentRegistry: string;
}

export interface AppConfig {
  readonly HORIZON_URL: string;
  readonly API_BASE_URL: string;
  readonly APP_URL: string;
  readonly USDC_ISSUER: string;
  readonly CONTRACT_IDS: ContractIdsConfig;
}

export type ContractIds = ContractIdsConfig;

export const HORIZON_URL = Object.freeze(
  process.env.NEXT_PUBLIC_HORIZON_URL || "https://horizon-testnet.stellar.org",
);

export const API_BASE_URL = Object.freeze(
  (() => {
    const url = process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080";
    if (
      typeof process !== "undefined" &&
      process.env.NODE_ENV === "production" &&
      (!process.env.NEXT_PUBLIC_API_BASE_URL ||
        process.env.NEXT_PUBLIC_API_BASE_URL === "")
    ) {
      console.warn(
        "[Warning] NEXT_PUBLIC_API_BASE_URL is not set in production. Falling back to http://localhost:8080",
      );
    }
    return url;
  })(),
);

export const APP_URL = Object.freeze(
  (() => {
    const url = process.env.NEXT_PUBLIC_APP_URL || "http://localhost:3000";
    if (
      typeof process !== "undefined" &&
      process.env.NODE_ENV === "production" &&
      (!process.env.NEXT_PUBLIC_APP_URL ||
        process.env.NEXT_PUBLIC_APP_URL === "")
    ) {
      console.warn(
        "[Warning] NEXT_PUBLIC_APP_URL is not set in production. Falling back to http://localhost:3000",
      );
    }
    return url;
  })(),
);

export const USDC_ISSUER = Object.freeze(
  process.env.NEXT_PUBLIC_USDC_ISSUER ||
    "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
);

export const CONTRACT_IDS: ContractIds = Object.freeze({
  registry: process.env.NEXT_PUBLIC_REGISTRY_CONTRACT_ID || "",
  invoice: process.env.NEXT_PUBLIC_INVOICE_CONTRACT_ID || "",
  pool: process.env.NEXT_PUBLIC_POOL_CONTRACT_ID || "",
  escrow: process.env.NEXT_PUBLIC_ESCROW_CONTRACT_ID || "",
  agentRegistry: process.env.NEXT_PUBLIC_AGENT_REGISTRY_CONTRACT_ID || "",
});

export const env: AppConfig = Object.freeze({
  HORIZON_URL,
  API_BASE_URL,
  APP_URL,
  USDC_ISSUER,
  CONTRACT_IDS,
});
