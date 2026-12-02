"use client";

import React from "react";
import { PageLayout } from "@/components/shared/PageLayout";
import { ErrorBoundary } from "@/components/shared/ErrorBoundary";
import {
  PoolPerformanceChart,
  PoolMaturityDistributionChart,
} from "@/components/shared/PoolPerformanceChart";
import { BuyerConcentrationChart } from "@/components/shared/BuyerConcentrationChart";
import { SkeletonShimmer } from "@/components/shared/SkeletonLoader";
import { useStats } from "@/hooks/useStats";

export function formatCompactUsdc(value: string | undefined): string | null {
  if (value === undefined) return null;
  const numeric = Number(value);
  if (!Number.isFinite(numeric)) return null;
  return `$${numeric.toLocaleString("en-US", {
    notation: "compact",
    maximumFractionDigits: 1,
  })}`;
}

function StatTile({
  label,
  value,
  isLoading,
  hasError,
}: {
  label: string;
  value: string | null;
  isLoading: boolean;
  hasError: boolean;
}) {
  return (
    <div className="rounded-lg border border-border bg-card p-5">
      <span className="block text-[10px] font-bold uppercase tracking-wider text-muted-foreground">
        {label}
      </span>
      {isLoading ? (
        <SkeletonShimmer className="mt-2 h-7 w-24" />
      ) : hasError || value === null ? (
        <span className="mt-1 block font-mono text-2xl font-bold text-muted-foreground">
          —
        </span>
      ) : (
        <span className="mt-1 block font-mono text-2xl font-bold text-foreground">
          {value}
        </span>
      )}
    </div>
  );
}

/**
 * Public protocol analytics dashboard. Intentionally wallet-free: every
 * tile and the performance chart render from unauthenticated indexer
 * endpoints so visitors and LPs can inspect TVL, volume, and utilization
 * without connecting a wallet.
 */
export default function AnalyticsClient() {
  const { stats, isLoading, error } = useStats();
  const hasError = error != null;

  return (
    <PageLayout>
      <div className="mx-auto max-w-5xl space-y-6 py-4">
        <div>
          <h1 className="text-xl font-bold uppercase text-foreground">
            Protocol Analytics
          </h1>
          <p className="mt-1 text-sm text-muted-foreground">
            Total value locked, funding volume, and pool utilization across the
            TrusTrove protocol.
          </p>
        </div>

        <section aria-label="Protocol statistics" className="space-y-3">
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
            <StatTile
              label="Total USDC Financed"
              value={formatCompactUsdc(stats?.total_usdc_financed)}
              isLoading={isLoading}
              hasError={hasError}
            />
            <StatTile
              label="Pool Utilization"
              value={
                stats
                  ? `${(stats.pool_utilization_bps / 100).toFixed(1)}%`
                  : null
              }
              isLoading={isLoading}
              hasError={hasError}
            />
            <StatTile
              label="Average Yield"
              value={
                stats ? `${(stats.average_yield_bps / 100).toFixed(2)}%` : null
              }
              isLoading={isLoading}
              hasError={hasError}
            />
            <StatTile
              label="Registered Issuers"
              value={stats ? String(stats.registered_issuers) : null}
              isLoading={isLoading}
              hasError={hasError}
            />
            <StatTile
              label="Total Invoices"
              value={
                stats ? stats.total_invoices.toLocaleString("en-US") : null
              }
              isLoading={isLoading}
              hasError={hasError}
            />
            <StatTile
              label="Active Invoices"
              value={
                stats
                  ? stats.active_invoice_count.toLocaleString("en-US")
                  : null
              }
              isLoading={isLoading}
              hasError={hasError}
            />
            <StatTile
              label="Invoices Repaid"
              value={stats ? stats.total_repaid.toLocaleString("en-US") : null}
              isLoading={isLoading}
              hasError={hasError}
            />
            <StatTile
              label="Invoices Defaulted"
              value={
                stats ? stats.total_defaulted.toLocaleString("en-US") : null
              }
              isLoading={isLoading}
              hasError={hasError}
            />
          </div>
          {hasError && (
            <p className="text-xs font-mono text-muted-foreground">
              Live stats are temporarily unavailable — showing placeholders.
            </p>
          )}
        </section>

        <ErrorBoundary context="PoolPerformanceChart">
          <PoolPerformanceChart />
        </ErrorBoundary>

        <ErrorBoundary context="PoolMaturityDistributionChart">
          <PoolMaturityDistributionChart />
        </ErrorBoundary>

        <ErrorBoundary context="BuyerConcentrationChart">
          <BuyerConcentrationChart />
        </ErrorBoundary>
      </div>
    </PageLayout>
  );
}
