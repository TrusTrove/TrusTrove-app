import type { Invoice } from "@/types";

/** Invoice plus the `listedAt` timestamp the indexer attaches (Unix seconds). */
export type InvoiceWithListedAt = Invoice & { listedAt?: number | null };

/** Fallback used until the contract's `get_expiry_window` has been read. */
export const DEFAULT_EXPIRY_WINDOW_SECONDS = 86_400;

/**
 * Whether a Listed invoice has outlived its listing window, i.e.
 * `listedAt + expiryWindow <= now`. Non-Listed invoices and invoices with no
 * `listedAt` are never stale.
 *
 * @param nowSeconds - Current Unix time in seconds; injectable for tests.
 */
export function isListingStale(
  invoice: InvoiceWithListedAt,
  expiryWindowSeconds: number,
  nowSeconds: number = Math.floor(Date.now() / 1000),
): boolean {
  if (invoice.status !== "Listed") return false;
  const listedAt = invoice.listedAt;
  if (!listedAt || listedAt <= 0) return false;
  return listedAt + expiryWindowSeconds <= nowSeconds;
}
