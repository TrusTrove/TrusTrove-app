import React from "react";
import type { AssetType } from "@/lib/assets";
import {
  computeSettlement,
  formatExactAmount,
  type SettlementLine,
} from "@/lib/invoiceSettlement";

interface SettlementComparisonProps {
  invoice: {
    faceValue: bigint;
    fundedAmount: bigint;
    discountBps: number;
    status: string;
    asset?: AssetType;
  };
}

function Line({
  label,
  line,
  asset,
}: {
  label: string;
  line: SettlementLine;
  asset: AssetType;
}) {
  return (
    <div
      className="bg-background/40 p-3 rounded border border-border/30 space-y-1"
      data-testid={`settlement-${label.toLowerCase().replace(/\s+/g, "-")}`}
    >
      <span className="text-[10px] text-muted-foreground font-bold uppercase block">
        {label}
      </span>
      <span className="text-foreground font-bold block">
        {line.amount === null ? "—" : formatExactAmount(line.amount, asset)}
      </span>
      <span
        className={
          line.state === "pending"
            ? "text-[9px] text-warning block"
            : "text-[9px] text-muted-foreground block"
        }
      >
        {line.note}
      </span>
    </div>
  );
}

/**
 * Invoice detail card that compares the agreed terms with what actually
 * happened: face value, advance, discount, repayment and any refund, with
 * exact stroop arithmetic and an explicit label on every value still pending.
 */
export function SettlementComparison({ invoice }: SettlementComparisonProps) {
  const asset: AssetType = invoice.asset ?? "USDC";
  const settlement = computeSettlement(invoice);

  return (
    <section
      aria-label="Settlement comparison"
      className="bg-card border border-border rounded-lg p-5 space-y-4 font-mono"
    >
      <h2 className="text-xs font-bold text-foreground uppercase tracking-wider border-b border-border/40 pb-2">
        Settlement: Expected vs Actual
      </h2>
      <div className="grid grid-cols-1 md:grid-cols-5 gap-4 text-xs">
        <Line
          label="Face Value"
          asset={asset}
          line={{
            amount: settlement.faceValue,
            state: "settled",
            note: "Agreed total due at maturity",
          }}
        />
        <Line label="Advance" asset={asset} line={settlement.advance} />
        <Line label="Discount" asset={asset} line={settlement.discount} />
        <Line label="Repayment" asset={asset} line={settlement.repayment} />
        <Line label="Refund" asset={asset} line={settlement.refund} />
      </div>
    </section>
  );
}
