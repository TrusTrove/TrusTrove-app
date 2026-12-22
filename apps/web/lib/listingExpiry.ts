import type { Invoice } from "@/types";

/** Invoice plus the `listedAt` timestamp the indexer attaches (Unix seconds). */
export type InvoiceWithListedAt = Invoice & { listedAt?: number | null };

/** Contract default for `get_expiry_window` (24 hours). */
export const DEFAULT_EXPIRY_WINDOW_SECONDS = 86_400;

/**
 * Listing expiry window in seconds. Set `NEXT_PUBLIC_LISTING_EXPIRY_WINDOW_SECONDS`
 * to match the deployed contract's `get_expiry_window` (also readable through
 * `InvoiceClient.getExpiryWindow`); falls back to the contract default.
 */
export function getListingExpiryWindowSeconds(
  raw: string | undefined = process.env
    .NEXT_PUBLIC_LISTING_EXPIRY_WINDOW_SECONDS,
): number {
  const parsed = Number(raw);
  return Number.isFinite(parsed) && parsed > 0
    ? Math.floor(parsed)
    : DEFAULT_EXPIRY_WINDOW_SECONDS;
}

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
