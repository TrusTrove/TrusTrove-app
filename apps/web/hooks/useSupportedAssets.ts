import { useCallback, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import type { AssetMetadata, PoolClient } from "@trusttrove/sdk";
import { useWalletStore } from "@/store/wallet";
import { CONTRACT_IDS, USDC_ISSUER } from "@/lib/env";
import {
  ASSET_OPTIONS,
  toFundingAssetOptions,
  type FundingAssetOption,
} from "@/lib/assets";

const poolContractID = CONTRACT_IDS.pool;

/**
 * Lists the picker choices for the invoice form's funding-asset selection.
 *
 * The pool contract is the source of truth for which funding assets a new
 * invoice may use (`get_supported_assets` + `get_asset_metadata`), so the
 * picker never offers an asset the contract would reject, and assets an admin
 * adds later appear without a redeploy. Reads are cached by react-query
 * (5-minute stale time) because the supported set changes rarely.
 *
 * While the contract read is in flight — or when it fails on a contract that
 * does not expose the read yet — the static {@link ASSET_OPTIONS} fallback
 * keeps the form usable; `isLoading` distinguishes the two states.
 */
export function useSupportedAssets() {
  const address = useWalletStore((s) => s.address);

  // The pool client (and the SDK import itself) is deferred until the query
  // actually runs, matching usePool's pattern (#995): landing and invoice
  // pages that never open the form do not pay for the import.
  const poolClientPromise = useRef<Promise<PoolClient> | null>(null);
  const getPoolClient = useCallback(() => {
    if (!poolClientPromise.current) {
      poolClientPromise.current = import("@trusttrove/sdk").then(
        ({ PoolClient: Client }) => new Client(poolContractID),
      );
    }
    return poolClientPromise.current;
  }, []);

  const assetsQuery = useQuery({
    queryKey: ["supportedFundingAssets"],
    staleTime: 5 * 60_000,
    gcTime: 10 * 60_000,
    retry: 1,
    queryFn: async (): Promise<AssetMetadata[]> => {
      const client = await getPoolClient();
      // Soroban simulations need a source account that exists on the network.
      // Prefer the connected wallet; before connect, the configured USDC
      // issuer stands in — it is a live account on both testnet and mainnet,
      // and it is only used to source a read-only simulation.
      const signerPublicKey = address ?? USDC_ISSUER;
      const contractIds = await client.getSupportedAssets(signerPublicKey);
      const metadata = await Promise.all(
        contractIds.map((contractId) =>
          client
            .getAssetMetadata(contractId, signerPublicKey)
            .catch(() => null),
        ),
      );
      return metadata.filter((entry): entry is AssetMetadata => entry !== null);
    },
  });

  const options: FundingAssetOption[] = assetsQuery.data
    ? toFundingAssetOptions(assetsQuery.data)
    : ASSET_OPTIONS.map((option) => ({
        value: option.value,
        label: option.label,
        code: option.value,
      }));

  return {
    /** Picker choices: contract-backed when loaded, static fallback otherwise. */
    options,
    /** True while the contract read is in flight. */
    isLoading: assetsQuery.isLoading,
    /** True when the contract read failed and the static fallback is shown. */
    isFallback: assetsQuery.data === undefined,
  };
}
