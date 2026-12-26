import React from "react";
import { Check, X } from "lucide-react";
import type { InvoiceEligibility } from "@/lib/invoiceEligibility";

export interface InvoiceEligibilityChecklistProps {
  eligibility: InvoiceEligibility;
  /** Optional id so a disabled action can reference the reason (aria-describedby). */
  id?: string;
}

/**
 * Checklist of the conditions behind a list/fund action (attested, risk under
 * the limit, pool capacity, not expired). Passing items are quiet; failing
 * items state the specific reason the action is blocked.
 */
export function InvoiceEligibilityChecklist({
  eligibility,
  id,
}: InvoiceEligibilityChecklistProps) {
  const heading =
    eligibility.action === "list"
      ? "Listing requirements"
      : "Funding requirements";

  return (
    <div
      id={id}
      data-testid="eligibility-checklist"
      data-blocked={eligibility.blocked}
      className="rounded border border-border bg-background/50 p-2 text-[10px] font-mono"
    >
      <p className="mb-1 font-bold uppercase tracking-wider text-muted-foreground">
        {heading}
      </p>
      <ul className="space-y-1">
        {eligibility.items.map((item) => (
          <li
            key={item.code}
            data-testid={`eligibility-${item.code}`}
            data-passed={item.passed}
            className={`flex items-start gap-1.5 ${
              item.passed
                ? "text-emerald-700 dark:text-emerald-400"
                : "text-rose-700 dark:text-rose-400"
            }`}
          >
            {item.passed ? (
              <Check aria-hidden="true" className="mt-0.5 h-3 w-3 shrink-0" />
            ) : (
              <X aria-hidden="true" className="mt-0.5 h-3 w-3 shrink-0" />
            )}
            <span>
              <span className="font-bold">{item.label}:</span>{" "}
              <span>{item.passed ? "OK" : "Blocked"}</span>
              {" — "}
              {item.detail}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
