import { useRef, useCallback } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  getInvoices,
  getAllInvoices,
  getInvoiceByID,
  createInvoice,
  PaginatedInvoices,
} from "@/lib/api";
import { useWalletStore } from "@/store/wallet";
import { DEFAULT_EXPIRY_WINDOW_SECONDS } from "@/lib/listingExpiry";
import { showSuccessToast } from "@/lib/toast";
import { createErrorHandler } from "@/lib/errors";
import { useTokenAllowance } from "./useTokenAllowance";
import type { AssetType, Invoice } from "@/types";
import type { InvoiceClient, PoolClient } from "@trusttrove/sdk";

const { handleMutationError } = createErrorHandler("useInvoices");

const invoiceContractID = process.env.NEXT_PUBLIC_INVOICE_CONTRACT_ID || "";
const poolContractID = process.env.NEXT_PUBLIC_POOL_CONTRACT_ID || "";

function invalidateInvoiceQueries(
  queryClient: ReturnType<typeof useQueryClient>,
  address?: string | null,
) {
  queryClient.invalidateQueries({ queryKey: ["invoices"] });
  queryClient.invalidateQueries({ queryKey: ["invoiceStats"] });
  queryClient.invalidateQueries({ queryKey: ["poolStats"] });
  if (address) {
    queryClient.invalidateQueries({ queryKey: ["lpPosition", address] });
  }
}

/**
 * Headline totals for an issuer's complete invoice set (all pages), used by
 * the SME dashboard summary stats row.
 */
export interface InvoiceStats {
  /** Number of invoices the issuer has created, across every page. */
  totalInvoicesCreated: number;
  /** Invoices currently listed and awaiting financing. */
  totalListed: number;
  /** Invoices in Funded, Active, or Confirmed state. */
  totalFundedActive: number;
  /** Invoices that have been fully repaid. */
  totalRepaid: number;
  /** Sum of `fundedAmount` across every invoice, in stroops. */
  totalFunded: bigint;
}

/** Zero-valued stats shown while the full-set query is loading. */
export const EMPTY_INVOICE_STATS: InvoiceStats = {
  totalInvoicesCreated: 0,
  totalListed: 0,
  totalFundedActive: 0,
  totalRepaid: 0,
  totalFunded: 0n,
};

/**
 * Aggregates headline stats over an arbitrary set of invoices. Pass the
 * issuer's *complete* invoice set (see `getAllInvoices`), not a paginated
 * slice, so the totals never change as the user pages through a table.
 *
 * @param invoices - The full invoice set to aggregate.
 * @returns An {@link InvoiceStats} with counts per status group and the total
 *   funded amount summed as `bigint`.
 */
export function computeInvoiceStats(invoices: Invoice[]): InvoiceStats {
  let totalFunded = 0n;
  let totalListed = 0;
  let totalFundedActive = 0;
  let totalRepaid = 0;

  for (const invoice of invoices) {
    totalFunded += invoice.fundedAmount ?? 0n;
    if (invoice.status === "Listed") totalListed += 1;
    if (
      invoice.status === "Funded" ||
      invoice.status === "Active" ||
      invoice.status === "Confirmed"
    ) {
      totalFundedActive += 1;
    }
    if (invoice.status === "Repaid") totalRepaid += 1;
  }

  return {
    totalInvoicesCreated: invoices.length,
    totalListed,
    totalFundedActive,
    totalRepaid,
    totalFunded,
  };
}

/**
 * Fetches and aggregates the issuer's *complete* invoice set, independent of
 * any table pagination. The query key contains only the issuer address, so
 * changing `page`/`limit` elsewhere on the page never refetches or alters these
 * stats (issue #874).
 *
 * @param issuer - The issuer's Stellar address; query is disabled without it.
 *   The only caller passes the connected wallet's address, so the query is
 *   additionally gated on the store's `connected` flag: a reload rehydrates the
 *   store as disconnected and no address-keyed query may fire while the UI
 *   shows a disconnected wallet (issue #636).
 * @returns An object containing:
 *   - `stats` — {@link InvoiceStats} over the full set (zeros while loading).
 *   - `isLoading` — `true` while the first full-set fetch is in flight.
 *   - `error` — Fetch error, or `null` if none.
 *   - `refetch` — Function to manually re-trigger the query.
 */
export function useInvoiceStats(issuer?: string) {
  const connected = useWalletStore((s) => s.connected);

  const statsQuery = useQuery<InvoiceStats>({
    queryKey: ["invoiceStats", issuer],
    queryFn: async ({ signal }) =>
      computeInvoiceStats(await getAllInvoices({ issuer }, { signal })),
    enabled: !!issuer && connected,
    refetchInterval: 15000,
    staleTime: 15000,
  });

  return {
    stats: statsQuery.data ?? EMPTY_INVOICE_STATS,
    isLoading: statsQuery.isLoading,
    error: statsQuery.error,
    refetch: statsQuery.refetch,
  };
}

export function useInvoicesList(filters?: {
  status?: string;
  issuer?: string;
  page?: number;
  limit?: number;
  enabled?: boolean;
}) {
  const invoicesQuery = useQuery<PaginatedInvoices>({
    queryKey: ["invoices", filters],
    queryFn: ({ signal }) => getInvoices(filters, { signal }),
    refetchInterval: 15000,
    staleTime: 15000,
    enabled: filters?.enabled ?? true,
  });

  return {
    invoices: invoicesQuery.data?.data ?? [],
    total: invoicesQuery.data?.total ?? 0,
    totalPages: invoicesQuery.data?.totalPages ?? 1,
    page: invoicesQuery.data?.page ?? filters?.page ?? 1,
    limit: invoicesQuery.data?.limit ?? filters?.limit ?? 20,
    isLoading: invoicesQuery.isLoading,
    error: invoicesQuery.error,
    refetch: invoicesQuery.refetch,
  };
}

export function useInvoiceList(filters?: {
  status?: string;
  issuer?: string;
  page?: number;
  limit?: number;
  enabled?: boolean;
}) {
  return useInvoicesList(filters);
}

const EMPTY_INVOICES: Invoice[] = [];

/**
 * Fetches the complete, unpaged invoice set matching `filters` (see
 * {@link getAllInvoices}). Use it when a filter the API cannot apply
 * server-side (amount, discount) must run over every matching invoice, so
 * counts and pagination can be derived from the filtered set rather than a
 * single server page.
 *
 * @param filters - Optional `status` / `issuer` server-side filters, plus
 *   `enabled` (default `true`) to gate the query.
 */
export function useAllInvoices(filters?: {
  status?: string;
  issuer?: string;
  enabled?: boolean;
}) {
  const { enabled = true, ...serverFilters } = filters ?? {};
  const allQuery = useQuery<Invoice[]>({
    queryKey: ["invoices", "all", serverFilters],
    queryFn: ({ signal }) => getAllInvoices(serverFilters, { signal }),
    refetchInterval: 15000,
    staleTime: 15000,
    enabled,
  });

  return {
    invoices: allQuery.data ?? EMPTY_INVOICES,
    isLoading: allQuery.isLoading,
    error: allQuery.error,
    refetch: allQuery.refetch,
  };
}

export function useInvoiceActions() {
  const queryClient = useQueryClient();
  const address = useWalletStore((s) => s.address);
  const { ensureAllowance } = useTokenAllowance();

  const invoiceClientRef = useRef<InvoiceClient | null>(null);
  const poolClientRef = useRef<PoolClient | null>(null);

  const getInvoiceClient = useCallback(async () => {
    if (!invoiceClientRef.current) {
      const { InvoiceClient } = await import("@trusttrove/sdk");
      invoiceClientRef.current = new InvoiceClient(invoiceContractID);
    }
    return invoiceClientRef.current;
  }, []);

  const getPoolClient = useCallback(async () => {
    if (!poolClientRef.current) {
      const { PoolClient } = await import("@trusttrove/sdk");
      poolClientRef.current = new PoolClient(poolContractID);
    }
    return poolClientRef.current;
  }, []);

  const createInvoiceMutation = useMutation({
    mutationFn: async ({
      buyer,
      faceValue,
      dueDate,
      asset,
    }: {
      buyer: string;
      faceValue: string;
      dueDate: number;
      asset?: AssetType;
    }) => {
      return createInvoice(buyer, faceValue, dueDate, asset);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Invoice Created");
    },
    onError: (error) => {
      handleMutationError(error, "Invoice Creation Failed");
    },
  });

  const listInvoiceMutation = useMutation({
    mutationFn: async ({
      invoiceId,
      discountBps,
    }: {
      invoiceId: string;
      discountBps: number;
    }) => {
      if (!address) throw new Error("Wallet not connected");
      const client = await getInvoiceClient();
      return client.listForFinancing(invoiceId, discountBps, address);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Invoice Listed for Financing");
    },
    onError: (error) => {
      handleMutationError(error, "Listing Failed");
    },
  });

  const fundInvoiceMutation = useMutation({
    mutationFn: async ({ invoiceId }: { invoiceId: string }) => {
      if (!address) throw new Error("Wallet not connected");
      const client = await getPoolClient();
      return client.fundInvoice(invoiceId, address);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Invoice Funded");
    },
    onError: (error) => {
      handleMutationError(error, "Funding Failed");
    },
  });

  const shipInvoiceMutation = useMutation({
    mutationFn: async ({ invoiceId }: { invoiceId: string }) => {
      if (!address) throw new Error("Wallet not connected");
      const client = await getInvoiceClient();
      return client.markShipped(invoiceId, address);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Invoice Shipped");
    },
    onError: (error) => {
      handleMutationError(error, "Shipping Failed");
    },
  });

  const confirmDeliveryMutation = useMutation({
    mutationFn: async ({ invoiceId }: { invoiceId: string }) => {
      if (!address) throw new Error("Wallet not connected");
      const invoice = await getInvoiceByID(invoiceId);
      const client = await getInvoiceClient();
      const onChainInvoice = await client.get(invoiceId, address);
      if (
        onChainInvoice.buyer !== invoice.buyer ||
        onChainInvoice.status !== "Active" ||
        invoice.status !== "Active" ||
        onChainInvoice.status !== invoice.status
      ) {
        throw new Error("Invoice changed, please retry");
      }
      return client.confirmDelivery(invoiceId, onChainInvoice.buyer, address);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Delivery Confirmed");
    },
    onError: (error) => {
      handleMutationError(error, "Confirmation Failed");
    },
  });

  const repayInvoiceMutation = useMutation({
    mutationFn: async ({ invoiceId }: { invoiceId: string }) => {
      if (!address) throw new Error("Wallet not connected");
      const client = await getInvoiceClient();
      const invoice = await client.get(invoiceId, address);
      try {
        await ensureAllowance(invoiceContractID, invoice.faceValue);
      } catch (allowanceErr: unknown) {
        const message =
          allowanceErr instanceof Error ? allowanceErr.message : "";
        if (
          message.toLowerCase().includes("user rejected") ||
          message.toLowerCase().includes("rejected") ||
          message.toLowerCase().includes("user denied") ||
          message.toLowerCase().includes("canceled")
        ) {
          throw new Error("Allowance rejected");
        }
        throw allowanceErr;
      }
      return client.repay(invoiceId, address);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Invoice Repaid");
    },
    onError: (error) => {
      handleMutationError(error, "Repayment Failed");
    },
  });

  const defaultInvoiceMutation = useMutation({
    mutationFn: async ({ invoiceId }: { invoiceId: string }) => {
      if (!address) throw new Error("Wallet not connected");
      const client = await getInvoiceClient();
      return client.triggerDefault(invoiceId, address);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Invoice Defaulted");
    },
    onError: (error) => {
      handleMutationError(error, "Default Action Failed");
    },
  });

  const expireListingMutation = useMutation({
    mutationFn: async ({ invoiceId }: { invoiceId: string }) => {
      if (!address) throw new Error("Wallet not connected");
      const client = await getInvoiceClient();
      return client.expireListing(invoiceId, address, address);
    },
    onSuccess: () => {
      invalidateInvoiceQueries(queryClient, address);
      showSuccessToast("Listing expired");
    },
    onError: (error) => {
      handleMutationError(error, "Expire Listing Failed");
    },
  });

  return {
    createInvoice: createInvoiceMutation.mutateAsync,
    isCreating: createInvoiceMutation.isPending,
    createError: createInvoiceMutation.error,
    listInvoice: listInvoiceMutation.mutateAsync,
    isListing: listInvoiceMutation.isPending,
    listError: listInvoiceMutation.error,
    fundInvoice: fundInvoiceMutation.mutateAsync,
    isFunding: fundInvoiceMutation.isPending,
    fundError: fundInvoiceMutation.error,
    shipInvoice: shipInvoiceMutation.mutateAsync,
    isShipping: shipInvoiceMutation.isPending,
    shipError: shipInvoiceMutation.error,
    confirmDelivery: confirmDeliveryMutation.mutateAsync,
    isConfirming: confirmDeliveryMutation.isPending,
    confirmError: confirmDeliveryMutation.error,
    repayInvoice: repayInvoiceMutation.mutateAsync,
    isRepaying: repayInvoiceMutation.isPending,
    repayError: repayInvoiceMutation.error,
    defaultInvoice: defaultInvoiceMutation.mutateAsync,
    isDefaulting: defaultInvoiceMutation.isPending,
    defaultError: defaultInvoiceMutation.error,
    expireListing: expireListingMutation.mutateAsync,
    isExpiring: expireListingMutation.isPending,
    expireError: expireListingMutation.error,
  };
}

/**
 * Reads the contract's listing expiry window (seconds), falling back to
 * DEFAULT_EXPIRY_WINDOW_SECONDS until it loads or when no wallet is connected.
 */
export function useExpiryWindow(): number {
  const address = useWalletStore((s) => s.address);
  const { data } = useQuery({
    queryKey: ["expiry-window", address],
    enabled: !!address,
    staleTime: 5 * 60 * 1000,
    queryFn: async () => {
      const { InvoiceClient } = await import("@trusttrove/sdk");
      return new InvoiceClient(invoiceContractID).getExpiryWindow(address!);
    },
  });
  return data ?? DEFAULT_EXPIRY_WINDOW_SECONDS;
}

export function useCreateInvoice() {
  const actions = useInvoiceActions();
  return {
    createInvoice: actions.createInvoice,
    isCreating: actions.isCreating,
    createError: actions.createError,
  };
}

export function useListInvoice() {
  const actions = useInvoiceActions();
  return {
    listInvoice: actions.listInvoice,
    isListing: actions.isListing,
    listError: actions.listError,
  };
}

export function useFundInvoice() {
  const actions = useInvoiceActions();
  return {
    fundInvoice: actions.fundInvoice,
    isFunding: actions.isFunding,
    fundError: actions.fundError,
  };
}

export function useShipInvoice() {
  const actions = useInvoiceActions();
  return {
    shipInvoice: actions.shipInvoice,
    isShipping: actions.isShipping,
    shipError: actions.shipError,
  };
}

export function useConfirmDelivery() {
  const actions = useInvoiceActions();
  return {
    confirmDelivery: actions.confirmDelivery,
    isConfirming: actions.isConfirming,
    confirmError: actions.confirmError,
  };
}

export function useRepayInvoice() {
  const actions = useInvoiceActions();
  return {
    repayInvoice: actions.repayInvoice,
    isRepaying: actions.isRepaying,
    repayError: actions.repayError,
  };
}

export function useDefaultInvoice() {
  const actions = useInvoiceActions();
  return {
    defaultInvoice: actions.defaultInvoice,
    isDefaulting: actions.isDefaulting,
    defaultError: actions.defaultError,
  };
}

export function useInvoices(filters?: {
  status?: string;
  issuer?: string;
  page?: number;
  limit?: number;
}) {
  const list = useInvoicesList(filters);
  const actions = useInvoiceActions();

  return {
    ...list,
    createInvoice: actions.createInvoice,
    isCreating: actions.isCreating,
    createError: actions.createError,
    listInvoice: actions.listInvoice,
    isListing: actions.isListing,
    listError: actions.listError,
    fundInvoice: actions.fundInvoice,
    isFunding: actions.isFunding,
    fundError: actions.fundError,
    shipInvoice: actions.shipInvoice,
    isShipping: actions.isShipping,
    shipError: actions.shipError,
    confirmDelivery: actions.confirmDelivery,
    isConfirming: actions.isConfirming,
    confirmError: actions.confirmError,
    repayInvoice: actions.repayInvoice,
    isRepaying: actions.isRepaying,
    repayError: actions.repayError,
    defaultInvoice: actions.defaultInvoice,
    isDefaulting: actions.isDefaulting,
    defaultError: actions.defaultError,
  };
}

export function useInvoice(
  id: string,
  options?: {
    /**
     * Invoice already fetched for this same page view (the server render of
     * `/invoice/[invoiceId]` needs it for `generateMetadata`). Seeding the
     * cache means the client does not issue a second request for data it was
     * handed, and the fresh timestamp keeps `staleTime` in charge of the next
     * refetch.
     */
    initialData?: Invoice;
  },
) {
  const invoiceQuery = useQuery({
    queryKey: ["invoice", id],
    queryFn: ({ signal }) => getInvoiceByID(id, { signal }),
    enabled: !!id,
    staleTime: 60000,
    initialData: options?.initialData,
  });

  return {
    invoice: invoiceQuery.data,
    isLoading: invoiceQuery.isLoading,
    error: invoiceQuery.error,
    refetch: invoiceQuery.refetch,
  };
}
