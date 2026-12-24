"use client";

import React, { useId, useState } from "react";
import { Invoice } from "@/types";
import { AmountTooltip } from "@/components/AmountTooltip";
import { InvoiceStatus } from "./InvoiceStatus";
import { VerificationBadge } from "./VerificationBadge";
import type { VerificationState } from "./VerificationBadge";
import { useInvoiceActions } from "@/hooks/useInvoices";
import {
  getListingExpiryWindowSeconds,
  isListingStale,
  type InvoiceWithListedAt,
} from "@/lib/listingExpiry";
import { Button } from "@/components/ui/button";
import { useWalletStore } from "@/store/wallet";
import { useProfile } from "@/hooks/useProfile";
import {
  Calendar,
  ShieldAlert,
  Copy,
  Check,
  Truck,
  Landmark,
  Wallet,
  CheckSquare,
  Clock,
} from "lucide-react";
import { truncateAddress } from "@/lib/format";
import { MAX_DISCOUNT_BPS, validateDiscountBps } from "@/lib/validation";
import { useConfirmDialogStore } from "@/store/confirmDialog";
import {
  evaluateInvoiceEligibility,
  getMaxListingRiskScoreBps,
} from "@/lib/invoiceEligibility";
import { InvoiceEligibilityChecklist } from "./InvoiceEligibilityChecklist";
import type { PoolLiquidityStats } from "@/lib/format";

interface InvoiceCardProps {
  invoice: Invoice;
  role?: "issuer" | "buyer" | "lp";
  onSelect?: (invoice: Invoice) => void;
  isSelected?: boolean;
  /** Current pool liquidity; enables the pool-capacity check before funding. */
  poolStats?: PoolLiquidityStats | null;
}

export const InvoiceCard = React.memo(function InvoiceCard({
  invoice,
  role,
  onSelect,
  isSelected,
  poolStats,
}: InvoiceCardProps) {
  const address = useWalletStore((s) => s.address);
  const { isVerified, isVerifiedError } = useProfile();
  const {
    listInvoice,
    fundInvoice,
    shipInvoice,
    confirmDelivery,
    repayInvoice,
    defaultInvoice,
    expireListing,
  } = useInvoiceActions();
  const expiryWindow = getListingExpiryWindowSeconds();
  const { request: requestConfirmation } = useConfirmDialogStore();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState(false);
  const [copiedBuyer, setCopiedBuyer] = useState(false);
  const [discountBpsInput, setDiscountBpsInput] = useState("200"); // default 2%
  const [showListForm, setShowListForm] = useState(false);
  const discountBpsId = useId();

  const copyToClipboard = async (text: string, type: "id" | "buyer") => {
    await navigator.clipboard.writeText(text);
    if (type === "id") {
      setCopiedId(true);
      setTimeout(() => setCopiedId(false), 2000);
    } else {
      setCopiedBuyer(true);
      setTimeout(() => setCopiedBuyer(false), 2000);
    }
  };

  const handleList = async () => {
    setLoading(true);
    setError(null);
    try {
      const bps = parseInt(discountBpsInput, 10);
      if (!validateDiscountBps(bps)) {
        throw new Error(
          `Discount basis points must be between 1 and ${MAX_DISCOUNT_BPS.toLocaleString()} (50%)`,
        );
      }
      await listInvoice({ invoiceId: invoice.id, discountBps: bps });
      setShowListForm(false);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to list invoice");
    } finally {
      setLoading(false);
    }
  };

  const handleAction = async (
    actionFn: () => Promise<boolean>,
    errorMsg: string,
  ) => {
    setLoading(true);
    setError(null);
    try {
      await actionFn();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : errorMsg);
    } finally {
      setLoading(false);
    }
  };

  // Due date calculation
  const nowSecs = Math.floor(Date.now() / 1000);
  const secondsRemaining = Number(invoice.dueDate) - nowSecs;
  const daysRemaining = Math.ceil(secondsRemaining / (24 * 3600));
  const isOverdue = secondsRemaining < 0;

  const showActions = !!address;
  const isStaleListing = isListingStale(
    invoice as InvoiceWithListedAt,
    expiryWindow,
    nowSecs,
  );

  // Derive per-invoice verification state from attestation fields
  const verificationState: VerificationState =
    invoice.riskScoreBps != null ? "verified" : "unverified";
  // "failed" is reserved for a future explicit failure signal from the indexer;
  // it is intentionally not wired to fake data here.

  // Explain why a list/fund action is blocked (attestation, risk limit, pool
  // capacity, expiry) instead of letting the contract simulation fail opaquely.
  const eligibilityAction =
    invoice.status === "Created" && role === "issuer"
      ? "list"
      : invoice.status === "Listed" && !isStaleListing && role === "lp"
        ? "fund"
        : null;
  const eligibility = eligibilityAction
    ? evaluateInvoiceEligibility({
        invoice,
        action: eligibilityAction,
        poolStats,
        maxListingRiskScoreBps: getMaxListingRiskScoreBps(),
        nowSecs,
      })
    : null;
  const eligibilityBlocked = eligibility?.blocked ?? false;
  const eligibilityId = `eligibility-${invoice.id}`;

  // Render actions depending on state
  return (
    <div
      onClick={() => onSelect?.(invoice)}
      className={`relative overflow-hidden bg-card border transition-all duration-300 rounded-lg p-5 cursor-pointer hover:-translate-y-0.5 ${
        isSelected
          ? "border-primary shadow-[0_0_24px_rgba(0,212,170,0.15)] bg-card"
          : "border-border hover:border-primary/50 hover:shadow-[0_0_24px_rgba(0,212,170,0.15)]"
      }`}
    >
      <div className="flex justify-between items-start mb-4">
        <div className="space-y-1">
          <div className="flex items-center gap-1.5">
            <span className="text-[10px] font-mono text-muted-foreground font-bold">
              INV#{truncateAddress(invoice.id)}
            </span>
            <button
              onClick={(e) => {
                e.stopPropagation();
                copyToClipboard(invoice.id, "id");
              }}
              className="text-muted-foreground hover:text-primary transition-colors p-0.5"
              aria-label="Copy invoice ID"
            >
              {copiedId ? (
                <Check className="w-3 h-3 text-emerald-700 dark:text-emerald-400" />
              ) : (
                <Copy className="w-3 h-3" />
              )}
            </button>
          </div>
          <h3 className="text-sm font-bold text-muted-foreground font-mono">
            Invoice obligation
          </h3>
        </div>
        <div className="flex items-center gap-2">
          <VerificationBadge
            state={verificationState}
            riskScoreBps={invoice.riskScoreBps}
          />
          <InvoiceStatus status={invoice.status} />
        </div>
      </div>

      {isStaleListing && (
        <p
          role="status"
          className="mb-3 text-[10px] font-bold font-mono uppercase tracking-wider text-rose-700 dark:text-rose-400"
        >
          Listing expired
        </p>
      )}

      <div className="grid grid-cols-2 gap-4 mb-4">
        <div>
          <span className="text-[10px] text-muted-foreground font-mono uppercase tracking-wider block">
            Face Value
          </span>
          <span className="text-lg font-bold font-mono text-foreground">
            <AmountTooltip
              amount={invoice.faceValue}
              asset={invoice.asset}
              className="cursor-help"
            />
          </span>
        </div>
        <div>
          <span className="text-[10px] text-muted-foreground font-mono uppercase tracking-wider block">
            Discount Rate
          </span>
          <span className="text-lg font-bold font-mono text-primary">
            {invoice.discountBps > 0
              ? `${(invoice.discountBps / 100).toFixed(2)}%`
              : "—"}
          </span>
        </div>
      </div>

      <div className="space-y-2 border-t border-border/40 pt-3 mb-4 text-xs font-mono">
        <div className="flex justify-between items-center">
          <span className="text-muted-foreground">Buyer Address:</span>
          <div className="flex items-center gap-1">
            <span className="text-foreground" title={invoice.buyer}>
              {truncateAddress(invoice.buyer)}
            </span>
            <button
              onClick={(e) => {
                e.stopPropagation();
                copyToClipboard(invoice.buyer, "buyer");
              }}
              className="text-muted-foreground hover:text-primary transition-colors"
              aria-label="Copy buyer address"
            >
              {copiedBuyer ? (
                <Check className="w-3 h-3 text-emerald-700 dark:text-emerald-400" />
              ) : (
                <Copy className="w-3 h-3" />
              )}
            </button>
          </div>
        </div>

        <div className="flex justify-between items-center">
          <span className="text-muted-foreground flex items-center gap-1">
            <Calendar className="w-3.5 h-3.5 text-muted-foreground" /> Due Date:
          </span>
          <span className="text-foreground">
            {new Date(invoice.dueDate * 1000).toLocaleDateString()}
          </span>
        </div>

        {/* Urgency signal: Days remaining */}
        {invoice.status !== "Repaid" && invoice.status !== "Defaulted" && (
          <div className="flex justify-between items-center bg-background/40 p-2 rounded border border-border/20 mt-1">
            <span className="text-muted-foreground flex items-center gap-1">
              <Clock className="w-3.5 h-3.5 text-muted-foreground" /> Due
              Status:
            </span>
            <span
              className={`text-xs font-bold font-mono ${isOverdue ? "text-amber-700 dark:text-amber-500 animate-pulse" : "text-foreground"}`}
            >
              {isOverdue ? (
                "OVERDUE"
              ) : (
                <span>
                  {daysRemaining} {daysRemaining === 1 ? "day" : "days"}{" "}
                  remaining
                </span>
              )}
            </span>
          </div>
        )}
      </div>

      {invoice.status !== "Created" && invoice.status !== "Listed" && (
        <div className="bg-background rounded border border-border/30 p-2.5 mb-4 text-[10px] font-mono space-y-1">
          <div className="flex justify-between">
            <span className="text-muted-foreground">Funded liquidity:</span>
            <span className="font-bold text-sky-700 dark:text-sky-400">
              <AmountTooltip
                amount={invoice.fundedAmount}
                asset={invoice.asset}
                className="cursor-help"
              />
            </span>
          </div>
          {invoice.fundedAt && (
            <div className="flex justify-between">
              <span className="text-muted-foreground">
                Liquidity timestamp:
              </span>
              <span className="text-muted-foreground">
                {new Date(invoice.fundedAt * 1000).toLocaleDateString()}
              </span>
            </div>
          )}
        </div>
      )}

      {error && (
        <div
          role="alert"
          className="mb-4 p-3 rounded bg-rose-500/10 border border-rose-500/20 text-rose-700 dark:text-rose-400 text-xs flex items-start gap-2"
        >
          <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" />
          <span className="font-mono">{error}</span>
        </div>
      )}

      {showActions && (
        <div className="space-y-2" onClick={(e) => e.stopPropagation()}>
          {isVerifiedError ? (
            <div className="p-2 border border-rose-500/20 bg-rose-500/5 text-rose-700 dark:text-rose-400 text-[9px] font-mono rounded flex items-start gap-1.5 mb-2 leading-normal">
              <ShieldAlert className="w-3.5 h-3.5 shrink-0 mt-0.5" />
              <span>Couldn&apos;t verify status, try again.</span>
            </div>
          ) : (
            !isVerified && (
              <div className="p-2 border border-amber-500/20 bg-amber-500/5 text-amber-700 dark:text-amber-500 text-[9px] font-mono rounded flex items-start gap-1.5 mb-2 leading-normal">
                <ShieldAlert className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                <span>
                  Verification required to execute smart contract operations.
                </span>
              </div>
            )
          )}

          {eligibility && (
            <InvoiceEligibilityChecklist
              eligibility={eligibility}
              id={eligibilityId}
            />
          )}

          {invoice.status === "Created" &&
            role === "issuer" &&
            !showListForm && (
              <Button
                className={`w-full font-bold uppercase tracking-wider text-xs rounded py-2 transition-all ${
                  isVerified && !eligibilityBlocked
                    ? "bg-primary hover:bg-primary/95 text-primary-foreground shadow-[0_0_15px_rgba(0,212,170,0.1)]"
                    : "bg-muted text-muted-foreground border border-border cursor-not-allowed opacity-60"
                }`}
                onClick={() => {
                  if (!isVerified || eligibilityBlocked) return;
                  setShowListForm(true);
                }}
                disabled={loading || !isVerified || eligibilityBlocked}
                aria-describedby={
                  eligibilityBlocked ? eligibilityId : undefined
                }
                title={eligibility?.reasons[0]?.detail}
              >
                Configure financing terms
              </Button>
            )}

          {showListForm && (
            <div className="bg-background p-3 border border-border rounded space-y-3">
              <div>
                <label
                  htmlFor={discountBpsId}
                  className="block text-[10px] font-bold font-mono text-muted-foreground uppercase tracking-wider mb-1"
                >
                  Discount Basis Points (e.g. 200 = 2.00%, max 5,000 = 50%)
                </label>
                <input
                  id={discountBpsId}
                  type="number"
                  min={1}
                  max={MAX_DISCOUNT_BPS}
                  step={1}
                  className="w-full bg-card border border-border rounded px-3 py-1.5 text-foreground font-mono text-xs focus:outline-none focus:border-primary"
                  value={discountBpsInput}
                  onChange={(e) => setDiscountBpsInput(e.target.value)}
                  disabled={!isVerified}
                />
              </div>
              <div className="flex gap-2">
                <Button
                  className="flex-1 border border-border bg-transparent hover:bg-muted text-foreground text-[10px] font-bold uppercase py-1"
                  onClick={() => setShowListForm(false)}
                >
                  Cancel
                </Button>
                <Button
                  className={`flex-1 font-bold uppercase text-[10px] py-1 ${
                    isVerified
                      ? "bg-primary hover:bg-primary/95 text-primary-foreground"
                      : "bg-muted text-muted-foreground border border-border cursor-not-allowed opacity-60"
                  }`}
                  onClick={handleList}
                  disabled={loading || !isVerified || eligibilityBlocked}
                >
                  {loading ? "SUBMITTING..." : "LIST TERMS"}
                </Button>
              </div>
            </div>
          )}

          {isStaleListing && (
            <Button
              className="w-full font-bold uppercase tracking-wider text-xs rounded py-2 bg-rose-600 hover:bg-rose-700 text-white"
              onClick={() => {
                requestConfirmation({
                  label: "Expire Listing",
                  invoiceId: invoice.id,
                  fn: () =>
                    handleAction(
                      () => expireListing({ invoiceId: invoice.id }),
                      "Failed to expire listing",
                    ),
                });
              }}
              disabled={loading}
            >
              {loading ? "EXPIRING ON-CHAIN..." : "EXPIRE LISTING"}
            </Button>
          )}

          {invoice.status === "Listed" && !isStaleListing && role === "lp" && (
            <Button
              className={`w-full font-bold uppercase tracking-wider text-xs rounded py-2 flex items-center justify-center gap-1.5 transition-all ${
                isVerified && !eligibilityBlocked
                  ? "bg-secondary hover:bg-secondary/95 text-secondary-foreground"
                  : "bg-muted text-muted-foreground border border-border cursor-not-allowed opacity-60"
              }`}
              onClick={() => {
                if (!isVerified || eligibilityBlocked) return;
                requestConfirmation({
                  label: "Fund Invoice",
                  invoiceId: invoice.id,
                  fn: () =>
                    handleAction(
                      () => fundInvoice({ invoiceId: invoice.id }),
                      "Failed to fund invoice",
                    ),
                });
              }}
              disabled={loading || !isVerified || eligibilityBlocked}
              aria-describedby={eligibilityBlocked ? eligibilityId : undefined}
              title={eligibility?.reasons[0]?.detail}
            >
              <Landmark className="w-3.5 h-3.5" />
              {loading ? "FUNDING ON-CHAIN..." : "FUND INVOICE"}
            </Button>
          )}

          {invoice.status === "Funded" && role === "issuer" && (
            <Button
              className={`w-full font-bold uppercase tracking-wider text-xs rounded py-2 flex items-center justify-center gap-1.5 transition-all ${
                isVerified
                  ? "bg-indigo-600 hover:bg-indigo-700 text-white"
                  : "bg-muted text-muted-foreground border border-border cursor-not-allowed opacity-60"
              }`}
              onClick={() => {
                if (!isVerified) return;
                requestConfirmation({
                  label: "Mark Goods Shipped",
                  invoiceId: invoice.id,
                  fn: () =>
                    handleAction(
                      () => shipInvoice({ invoiceId: invoice.id }),
                      "Failed to mark as shipped",
                    ),
                });
              }}
              disabled={loading || !isVerified}
            >
              <Truck className="w-3.5 h-3.5" />
              {loading ? "SHIPPING..." : "MARK GOODS SHIPPED"}
            </Button>
          )}

          {invoice.status === "Active" &&
            role === "buyer" &&
            !invoice.buyerConfirmed && (
              <Button
                className={`w-full font-bold uppercase tracking-wider text-xs rounded py-2 flex items-center justify-center gap-1.5 transition-all ${
                  isVerified
                    ? "bg-sky-700 hover:bg-sky-800 text-white"
                    : "bg-muted text-muted-foreground border border-border cursor-not-allowed opacity-60"
                }`}
                onClick={() => {
                  if (!isVerified) return;
                  requestConfirmation({
                    label: "Confirm Delivery",
                    invoiceId: invoice.id,
                    fn: () =>
                      handleAction(
                        () => confirmDelivery({ invoiceId: invoice.id }),
                        "Failed to confirm delivery",
                      ),
                  });
                }}
                disabled={loading || !isVerified}
              >
                <CheckSquare className="w-3.5 h-3.5" />
                {loading ? "CONFIRMING..." : "CONFIRM DELIVERY"}
              </Button>
            )}

          {invoice.status === "Confirmed" && role === "buyer" && (
            <Button
              className={`w-full font-bold uppercase tracking-wider text-xs rounded py-2 flex items-center justify-center gap-1.5 transition-all ${
                isVerified
                  ? "bg-emerald-700 hover:bg-emerald-800 text-white"
                  : "bg-muted text-muted-foreground border border-border cursor-not-allowed opacity-60"
              }`}
              onClick={() => {
                if (!isVerified) return;
                requestConfirmation({
                  label: "Repay Invoice",
                  invoiceId: invoice.id,
                  fn: () =>
                    handleAction(
                      () => repayInvoice({ invoiceId: invoice.id }),
                      "Failed to repay invoice",
                    ),
                });
              }}
              disabled={loading || !isVerified}
            >
              <Wallet className="w-3.5 h-3.5" />
              {loading ? "REPAYING..." : "REPAY INVOICE"}
            </Button>
          )}

          {invoice.status === "Active" && isOverdue && (
            <Button
              className={`w-full font-bold uppercase tracking-wider text-xs rounded py-2 flex items-center justify-center gap-1.5 transition-all ${
                isVerified
                  ? "bg-amber-700 hover:bg-amber-800 text-white"
                  : "bg-muted text-muted-foreground border border-border cursor-not-allowed opacity-60"
              }`}
              onClick={() => {
                if (!isVerified) return;
                requestConfirmation({
                  label: "Trigger Default",
                  invoiceId: invoice.id,
                  fn: () =>
                    handleAction(
                      () => defaultInvoice({ invoiceId: invoice.id }),
                      "Failed to trigger default",
                    ),
                });
              }}
              disabled={loading || !isVerified}
            >
              <ShieldAlert className="w-3.5 h-3.5" />
              {loading ? "TRIGGERING DEFAULT..." : "TRIGGER DEFAULT"}
            </Button>
          )}
        </div>
      )}
    </div>
  );
});
