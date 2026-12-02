"use client";

import React, { useState } from "react";
import { useQueryClient, type QueryKey } from "@tanstack/react-query";
import { useRecentEvents } from "@/hooks/useEvents";
import { StaleDataIndicator } from "./StaleDataIndicator";

/** How long after the newest indexed event before the view is flagged stale. */
export const DEFAULT_STALE_AFTER_SECONDS = 5 * 60;

export interface IndexedDataStatusProps {
  /** React Query keys whose data this indicator vouches for; refreshed on demand. */
  queryKeys: QueryKey[];
  /** Seconds since the newest indexed event after which the data is flagged stale. */
  staleAfterSeconds?: number;
  className?: string;
}

/**
 * Shows the last ledger/time the indexer has processed next to an indexed view
 * (invoices, pool data) and flags it as stale when the indexer is behind.
 *
 * "Refresh" only re-reads indexer data: it invalidates the given read queries
 * and the indexer-status query. It never resubmits a transaction.
 */
export function IndexedDataStatus({
  queryKeys,
  staleAfterSeconds = DEFAULT_STALE_AFTER_SECONDS,
  className,
}: IndexedDataStatusProps) {
  const queryClient = useQueryClient();
  const { events, error, refetch } = useRecentEvents(1, {
    refetchInterval: 30_000,
  });
  const [isRefreshing, setIsRefreshing] = useState(false);

  const latest = events[0];
  const nowSeconds = Math.floor(Date.now() / 1000);
  const isStale =
    Boolean(error) ||
    (latest !== undefined &&
      nowSeconds - latest.ledger_closed_at > staleAfterSeconds);

  const handleRefresh = async () => {
    setIsRefreshing(true);
    try {
      await Promise.all([
        refetch(),
        ...queryKeys.map((queryKey) =>
          queryClient.invalidateQueries({ queryKey }),
        ),
      ]);
    } finally {
      setIsRefreshing(false);
    }
  };

  return (
    <StaleDataIndicator
      lastIndexedLedger={latest?.ledger}
      lastIndexedAt={latest?.ledger_closed_at}
      isStale={isStale}
      onRefresh={handleRefresh}
      isRefreshing={isRefreshing}
      className={className}
    />
  );
}
