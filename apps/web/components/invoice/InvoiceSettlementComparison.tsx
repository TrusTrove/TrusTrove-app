"use client";

import React, { useId, useState } from "react";
import { ChevronDown, ChevronUp, Scale, ShieldAlert } from "lucide-react";
import {
  formatExactSettlementAmount,
  formatSignedSettlementAmount,
  useInvoiceSettlement,
  type InvoiceWithSettlementMetadata,
  type SettlementRowState,
} from "@/hooks/useInvoiceSettlement";

interface InvoiceSettlementComparisonProps {
  invoice: InvoiceWithSettlementMetadata | null | undefined;
}

function stateBadgeClass(state: SettlementRowState): string {
  switch (state) {
    case "settled":
      return "border-success/40 bg-success/10 text-success";
    case "pending":
      return "border-warning/40 bg-warning/10 text-warning";
    case "defaulted":
      return "border-destructive/40 bg-destructive/10 text-destructive";
    case "locked":
    default:
      return "border-border bg-background/60 text-muted-foreground";
  }
}

function stateBadgeLabel(state: SettlementRowState): string {
  switch (state) {
    case "settled":
      return "Settled";
    case "pending":
      return "Pending";
    case "defaulted":
      return "Defaulted";
    case "locked":
    default:
      return "Locked";
  }
}

export function InvoiceSettlementComparison({
  invoice,
}: InvoiceSettlementComparisonProps) {
  const settlement = useInvoiceSettlement(invoice);
  const [showDetails, setShowDetails] = useState(false);
  const headingId = useId();
  const detailsId = useId();

  if (!settlement) {
    return (
      <section
        aria-labelledby={headingId}
        className="bg-card border border-border rounded-lg p-5 space-y-3"
      >
        <h2
          id={headingId}
          className="text-xs font-bold font-mono text-foreground uppercase tracking-wider border-b border-border/40 pb-2 flex items-center gap-1.5"
        >
          <Scale className="w-3.5 h-3.5 text-primary" aria-hidden="true" />
          Expected vs. Actual Settlement
        </h2>
        <p className="text-xs font-mono text-muted-foreground">
          No settlement data available for this invoice.
        </p>
      </section>
    );
  }

  if (!settlement.isValid) {
    return (
      <section
        aria-labelledby={headingId}
        className="bg-card border border-border rounded-lg p-5 space-y-3"
      >
        <h2
          id={headingId}
          className="text-xs font-bold font-mono text-foreground uppercase tracking-wider border-b border-border/40 pb-2 flex items-center gap-1.5"
        >
          <Scale className="w-3.5 h-3.5 text-primary" aria-hidden="true" />
          Expected vs. Actual Settlement
        </h2>
        <div
          role="alert"
          className="flex items-start gap-2 rounded border border-destructive/40 bg-destructive/10 p-3 text-xs font-mono text-destructive"
        >
          <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
          <span>
            Unable to compute settlement comparison: {settlement.error}
          </span>
        </div>
      </section>
    );
  }

  return (
    <section
      aria-labelledby={headingId}
      className="bg-card border border-border rounded-lg p-5 space-y-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/40 pb-2">
        <h2
          id={headingId}
          className="text-xs font-bold font-mono text-foreground uppercase tracking-wider flex items-center gap-1.5"
        >
          <Scale className="w-3.5 h-3.5 text-primary" aria-hidden="true" />
          Expected vs. Actual Settlement
        </h2>
        <button
          type="button"
          onClick={() => setShowDetails((prev) => !prev)}
          aria-expanded={showDetails}
          aria-controls={detailsId}
          className="inline-flex items-center gap-1 rounded border border-border bg-background/60 px-2.5 py-1 text-[11px] font-mono font-bold uppercase tracking-wider text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
        >
          {showDetails ? (
            <>
              <span>Hide calculation details</span>
              <ChevronUp className="w-3.5 h-3.5" aria-hidden="true" />
            </>
          ) : (
            <>
              <span>Show calculation details</span>
              <ChevronDown className="w-3.5 h-3.5" aria-hidden="true" />
            </>
          )}
        </button>
      </div>

      <p className="text-xs font-mono text-muted-foreground leading-relaxed">
        {settlement.summaryText}
      </p>

      <div className="overflow-x-auto">
        <table className="w-full min-w-[540px] border-collapse font-mono text-xs">
          <thead>
            <tr className="border-b border-border/50 text-left text-[10px] font-bold uppercase tracking-wider text-muted-foreground">
              <th scope="col" className="py-2 pr-3">
                Settlement Item
              </th>
              <th scope="col" className="py-2 px-3">
                Expected
              </th>
              <th scope="col" className="py-2 px-3">
                Actual
              </th>
              <th scope="col" className="py-2 pl-3 text-right">
                Difference / Status
              </th>
            </tr>
          </thead>
          <tbody>
            {settlement.rows.map((row) => (
              <tr
                key={row.key}
                className="border-b border-border/30 last:border-b-0"
              >
                <th
                  scope="row"
                  className="py-3 pr-3 text-left font-bold text-foreground align-top"
                >
                  <span className="block">{row.label}</span>
                  <span className="block text-[10px] font-normal text-muted-foreground mt-0.5">
                    {row.note}
                  </span>
                </th>
                <td className="py-3 px-3 align-top">
                  <span
                    className={
                      row.expected === "Pending"
                        ? "font-bold text-warning"
                        : "font-bold text-foreground"
                    }
                  >
                    {row.expected}
                  </span>
                </td>
                <td className="py-3 px-3 align-top">
                  {row.actual === "Pending" ? (
                    <span
                      className={`inline-flex items-center rounded border px-1.5 py-0.5 text-[10px] font-bold uppercase ${stateBadgeClass("pending")}`}
                    >
                      Pending
                    </span>
                  ) : (
                    <span className="font-bold text-foreground">
                      {row.actual}
                    </span>
                  )}
                </td>
                <td className="py-3 pl-3 text-right align-top">
                  <span className="block font-bold text-foreground">
                    {row.variance}
                  </span>
                  <span
                    className={`mt-1 inline-flex items-center rounded border px-1.5 py-0.5 text-[10px] font-bold uppercase ${stateBadgeClass(row.state)}`}
                  >
                    {stateBadgeLabel(row.state)}
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {showDetails && (
        <div
          id={detailsId}
          className="rounded border border-border/40 bg-background/50 p-3.5 font-mono text-xs space-y-2"
        >
          <div className="flex flex-wrap justify-between gap-2">
            <span className="text-muted-foreground">Agreed Discount Rate:</span>
            <span className="font-bold text-foreground">
              {settlement.isDiscountAgreed
                ? `${settlement.discountBps} bps (${(settlement.discountBps / 100).toFixed(2)}%)`
                : "Pending listing"}
            </span>
          </div>
          <div className="flex flex-wrap justify-between gap-2">
            <span className="text-muted-foreground">
              Expected Proceeds Formula:
            </span>
            <span className="font-bold text-foreground">
              {settlement.expectedDiscount !== null &&
              settlement.expectedAdvance !== null
                ? `${formatExactSettlementAmount(settlement.faceValue, settlement.asset)} − ${formatExactSettlementAmount(settlement.expectedDiscount, settlement.asset)} = ${formatExactSettlementAmount(settlement.expectedAdvance, settlement.asset)}`
                : "Pending listing rate"}
            </span>
          </div>
          <div className="flex flex-wrap justify-between gap-2">
            <span className="text-muted-foreground">
              Actual Proceeds Variance:
            </span>
            <span className="font-bold text-primary">
              {settlement.proceedsVariance !== null
                ? formatSignedSettlementAmount(
                    settlement.proceedsVariance,
                    settlement.asset,
                  )
                : "Pending funding"}
            </span>
          </div>
        </div>
      )}
    </section>
  );
}
