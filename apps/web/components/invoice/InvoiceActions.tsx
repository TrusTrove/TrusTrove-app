import React from "react";
import { Invoice } from "@/types";

interface InvoiceActionsProps {
  invoice: Invoice;
  onExpireListing?: (id: string) => void;
}

export function InvoiceActions({ invoice, onExpireListing }: InvoiceActionsProps) {
  const isListed = invoice.status === "Listed";
  const listedAt = (invoice as any).listedAt || 0;
  const expiryWindow = 86400; // Default 24h window if not specified
  const isStale = isListed && listedAt > 0 && Math.floor(Date.now() / 1000) - listedAt > expiryWindow;

  if (!isStale) return null;

  return (
    <div className="flex items-center gap-2">
      <span className="text-sm text-rose-400">Listing expired</span>
      {onExpireListing && (
        <button
          onClick={() => onExpireListing(invoice.id)}
          className="px-3 py-1 bg-rose-500 text-white rounded text-sm hover:bg-rose-600 transition-colors"
        >
          Expire Listing
        </button>
      )}
    </div>
  );
}
