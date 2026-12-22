import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Invoice } from "@/types";
import { isListingStale, type InvoiceWithListedAt } from "./listingExpiry";

const NOW = 1_700_000_000;
const WINDOW = 3_600;

function invoice(overrides: Partial<InvoiceWithListedAt>): InvoiceWithListedAt {
  return { status: "Listed", listedAt: NOW - 10, ...overrides } as Invoice &
    InvoiceWithListedAt;
}

describe("isListingStale", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW * 1000);
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("is not stale inside the expiry window", () => {
    expect(
      isListingStale(invoice({ listedAt: NOW - WINDOW + 1 }), WINDOW),
    ).toBe(false);
  });

  it("is stale exactly when listedAt + window is reached", () => {
    expect(isListingStale(invoice({ listedAt: NOW - WINDOW }), WINDOW)).toBe(
      true,
    );
  });

  it("becomes stale as the mocked clock advances", () => {
    const listing = invoice({ listedAt: NOW });
    expect(isListingStale(listing, WINDOW)).toBe(false);
    vi.setSystemTime((NOW + WINDOW) * 1000);
    expect(isListingStale(listing, WINDOW)).toBe(true);
  });

  it("ignores invoices that are not Listed", () => {
    expect(
      isListingStale(invoice({ status: "Funded", listedAt: 1 }), WINDOW),
    ).toBe(false);
    expect(
      isListingStale(invoice({ status: "Expired", listedAt: 1 }), WINDOW),
    ).toBe(false);
  });

  it("ignores listings without a listedAt timestamp", () => {
    expect(isListingStale(invoice({ listedAt: null }), WINDOW)).toBe(false);
    expect(isListingStale(invoice({ listedAt: undefined }), WINDOW)).toBe(
      false,
    );
  });

  it("accepts an explicit clock", () => {
    expect(isListingStale(invoice({ listedAt: 100 }), 50, 150)).toBe(true);
    expect(isListingStale(invoice({ listedAt: 100 }), 50, 149)).toBe(false);
  });
});
