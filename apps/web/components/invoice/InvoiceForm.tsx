"use client";

import React, { useId, useMemo, useState } from "react";
import { endOfDay, parse } from "date-fns";
import {
  MIN_INVOICE_LIFETIME_DAYS,
  useInvoiceActions,
  useInvoiceMaxLifetime,
} from "@/hooks/useInvoices";
import { Button } from "@/components/ui/button";
import { ShieldAlert, PlusCircle } from "lucide-react";
import type { AssetType } from "@/types";
import { ASSET_OPTIONS } from "@/lib/assets";
import { AmountInput } from "@/components/shared/AmountInput";
import { useWalletStore } from "@/store/wallet";
import { DatePicker } from "@/components/ui/date-picker";
import { getErrorMessage } from "@/lib/errors";
import { updateInvoiceStatus } from "@/lib/api";

import { CONTRACT_IDS } from "@/lib/env";

/**
 * Parses a `yyyy-MM-dd` string from the DatePicker as local midnight so
 * comparisons against local `today` stay aligned in every timezone (#1472).
 */
export function parseLocalDueDate(value: string): Date {
  return parse(value, "yyyy-MM-dd", new Date());
}

/**
 * Converts a `yyyy-MM-dd` due date to a Unix timestamp in seconds for the end
 * of that local calendar day (`23:59:59` local time). Sending end of day keeps
 * the due date on the picked day in every timezone, including UTC-negative
 * ones where UTC midnight belongs to the previous evening (#1472).
 */
export function toDueDateTimestamp(value: string): number {
  return Math.floor(endOfDay(parseLocalDueDate(value)).getTime() / 1000);
}

/** Local-midnight due-date bounds for the given maximum lifetime in days. */
export function getDueDateBounds(
  today: Date,
  maxLifetimeDays: number,
): { minDate: Date; maxDate: Date } {
  const startOfToday = new Date(today);
  startOfToday.setHours(0, 0, 0, 0);
  const minDate = new Date(startOfToday);
  minDate.setDate(minDate.getDate() + MIN_INVOICE_LIFETIME_DAYS);
  const maxDate = new Date(startOfToday);
  maxDate.setDate(maxDate.getDate() + maxLifetimeDays);
  return { minDate, maxDate };
}

const invoiceContractID = CONTRACT_IDS.invoice;

const getStellarSdk = () => import("@stellar/stellar-sdk");
const getTrustroveSdk = () => import("@trusttrove/sdk");

interface InvoiceFormProps {
  onSuccess?: () => void;
}

/**
 * Mark an invoice as cancelled after its off-chain creation succeeds but its
 * immediate on-chain listing cannot be completed. This keeps the API state
 * from presenting the invoice as waiting for a listing transaction forever.
 */
async function cancelCreatedInvoice(invoiceId: string) {
  await updateInvoiceStatus(invoiceId, "Cancelled");
}

export function InvoiceForm({ onSuccess }: InvoiceFormProps) {
  const { createInvoice, isCreating, listInvoice } = useInvoiceActions();
  const { maxLifetimeDays } = useInvoiceMaxLifetime();
  const address = useWalletStore((s) => s.address);

  // Stable, unique ids so the labels/helper text are programmatically linked
  // to their controls instead of relying on placeholders (#998).
  const fieldId = useId();
  const buyerId = `${fieldId}-buyer`;
  const assetId = `${fieldId}-asset`;
  const dueDateId = `${fieldId}-due-date`;
  const dueDateHelpId = `${fieldId}-due-date-help`;

  const [buyer, setBuyer] = useState("");
  const [faceValue, setFaceValue] = useState("");
  const [asset, setAsset] = useState<AssetType>("USDC");
  const [dueDate, setDueDate] = useState("");
  const [documentFingerprint, setDocumentFingerprint] = useState("");
  const [discountBps, setDiscountBps] = useState(200);
  const [immediateList, setImmediateList] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [step, setStep] = useState<1 | 2>(1);
  const [isListing, setIsListing] = useState(false);

  const parsedValue = useMemo(
    () => parseFloat(faceValue.replace(/,/g, "")) || 0,
    [faceValue],
  );
  const faceValueStroops = useMemo(
    () => BigInt(Math.floor(parsedValue * 10_000_000)),
    [parsedValue],
  );
  const discountPaidStroops = useMemo(
    () => (faceValueStroops * BigInt(discountBps)) / 10000n,
    [faceValueStroops, discountBps],
  );
  const payoutStroops = useMemo(
    () => faceValueStroops - discountPaidStroops,
    [faceValueStroops, discountPaidStroops],
  );
  const discountPaid = useMemo(
    () => Number(discountPaidStroops) / 10_000_000,
    [discountPaidStroops],
  );
  const payoutAmount = useMemo(
    () => Number(payoutStroops) / 10_000_000,
    [payoutStroops],
  );

  const handleNextStep = async (event: React.FormEvent) => {
    event.preventDefault();
    setError(null);

    const trimmedBuyer = buyer.trim();
    const { StrKey } = await getStellarSdk();
    if (!trimmedBuyer || !StrKey.isValidEd25519PublicKey(trimmedBuyer)) {
      setError(
        "Buyer must be a valid Stellar public key (G... account address)",
      );
      return;
    }
    if (trimmedBuyer !== buyer) setBuyer(trimmedBuyer);

    if (parsedValue <= 0) {
      setError("Face value must be a positive number");
      return;
    }

    if (!dueDate) {
      setError("Please select a due date");
      return;
    }

    const selectedDate = parseLocalDueDate(dueDate);
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    if (selectedDate.getTime() <= today.getTime()) {
      setError("Due date must be in the future");
      return;
    }

    const { minDate, maxDate } = getDueDateBounds(today, maxLifetimeDays);
    if (selectedDate.getTime() < minDate.getTime()) {
      setError(
        `Due date must be at least ${MIN_INVOICE_LIFETIME_DAYS} days from today`,
      );
      return;
    }
    if (selectedDate.getTime() > maxDate.getTime()) {
      setError(`Due date must be within ${maxLifetimeDays} days from today`);
      return;
    }

    const trimmedFp = documentFingerprint.trim();
    if (!trimmedFp) {
      setError("Please provide document fingerprints (SHA-256 hash)");
      return;
    }
    if (trimmedFp !== documentFingerprint) setDocumentFingerprint(trimmedFp);

    setStep(2);
  };

  const handleCreate = async () => {
    setError(null);
    let createdInvoiceId: string | null = null;
    let listingFailed = false;

    try {
      const faceValueStroops = BigInt(
        Math.floor(parsedValue * 10_000_000),
      ).toString();
      const dueDateTimestamp = toDueDateTimestamp(dueDate);

      const response = await createInvoice({
        buyer,
        faceValue: faceValueStroops,
        dueDate: dueDateTimestamp,
        asset,
      });

      createdInvoiceId = response.invoice_id || null;
      if (!createdInvoiceId) {
        throw new Error("Invoice creation did not return a valid invoice ID");
      }
      if (!response.transaction_hash) {
        throw new Error("Invoice creation did not return a transaction hash");
      }

      if (immediateList) {
        listingFailed = true;
        setIsListing(true);

        if (!address) {
          throw new Error("Connect your wallet before listing the invoice");
        }

        try {
          const [{ InvoiceClient }, { xdr, nativeToScVal }] = await Promise.all(
            [getTrustroveSdk(), getStellarSdk()],
          );
          const invoiceClient = new InvoiceClient(invoiceContractID);
          const args = [
            xdr.ScVal.scvBytes(Buffer.from(createdInvoiceId, "hex")),
            nativeToScVal(discountBps, { type: "u32" }),
          ];

          await invoiceClient.simulateTransaction(
            "list_for_financing",
            args,
            address,
          );
        } catch (simulationError: unknown) {
          throw new Error(
            `Simulation failed: ${getErrorMessage(simulationError)}`,
          );
        }

        await listInvoice({
          invoiceId: createdInvoiceId,
          discountBps,
        });
        listingFailed = false;
      }

      setBuyer("");
      setFaceValue("");
      setDueDate("");
      setDocumentFingerprint("");
      setStep(1);
      onSuccess?.();
    } catch (creationOrListingError: unknown) {
      const originalMessage = getErrorMessage(creationOrListingError);

      if (createdInvoiceId && listingFailed) {
        try {
          await cancelCreatedInvoice(createdInvoiceId);
          setError(
            `${originalMessage}. The created invoice was cancelled and will not remain pending listing.`,
          );
        } catch (cleanupError: unknown) {
          setError(
            `${originalMessage}. We could not automatically cancel the created invoice; please refresh and contact support if it remains visible.`,
          );
          console.error("Failed to cancel invoice after listing failure", {
            invoiceId: createdInvoiceId,
            error: cleanupError,
          });
        }
      } else {
        setError(originalMessage);
      }
    } finally {
      setIsListing(false);
    }
  };

  const isBusy = isCreating || isListing;
  const dueDateBounds = useMemo(
    () => getDueDateBounds(new Date(), maxLifetimeDays),
    [maxLifetimeDays],
  );

  return (
    <div className="space-y-5">
      {error && (
        <div
          role="alert"
          className="p-3 bg-destructive/10 border border-destructive/30 rounded text-destructive text-xs font-mono"
        >
          {error}
        </div>
      )}
      <div className="flex items-center gap-2 mb-4 border-b border-border/40 pb-3">
        <PlusCircle className="w-4 h-4 text-primary shrink-0" />
        <h2 className="text-sm font-bold font-mono tracking-wider uppercase text-white">
          Create trade Invoice
        </h2>
      </div>

      <div className="flex items-center gap-2 mb-5 px-1">
        <div
          className={`flex items-center gap-1.5 ${step === 1 ? "text-primary" : "text-emerald-400"}`}
        >
          <div
            className={`w-6 h-6 rounded-full flex items-center justify-center text-[10px] font-bold font-mono border ${step === 1 ? "bg-primary/20 border-primary text-primary" : "bg-emerald-400/20 border-emerald-400 text-emerald-400"}`}
          >
            1
          </div>
          <span className="text-[10px] font-bold font-mono uppercase tracking-wider">
            Terms
          </span>
        </div>
        <div
          className={`flex-1 h-px mx-1 ${step === 2 ? "bg-emerald-400/50" : "bg-border"}`}
        />
        <div
          className={`flex items-center gap-1.5 ${step === 2 ? "text-primary" : "text-slate-500"}`}
        >
          <div
            className={`w-6 h-6 rounded-full flex items-center justify-center text-[10px] font-bold font-mono border ${step === 2 ? "bg-primary/20 border-primary text-primary" : "bg-slate-800 border-border text-slate-500"}`}
          >
            2
          </div>
          <span className="text-[10px] font-bold font-mono uppercase tracking-wider">
            Sign
          </span>
        </div>
      </div>

      {step === 1 ? (
        <form onSubmit={handleNextStep} className="space-y-4">
          <div className="space-y-1">
            <label
              htmlFor={buyerId}
              className="block text-[10px] font-bold font-mono text-slate-500 uppercase tracking-wider"
            >
              Buyer Wallet Address
            </label>
            <input
              id={buyerId}
              type="text"
              placeholder="e.g. GBBD47IF6L... (Stellar Public Key)"
              className="w-full bg-[#080c10] border border-border rounded px-3 py-2.5 text-white text-xs font-mono focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary transition-all min-h-[44px]"
              value={buyer}
              onChange={(event) => setBuyer(event.target.value)}
              required
            />
          </div>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
            <div className="min-w-0 space-y-1 sm:col-span-2">
              <AmountInput
                value={faceValue}
                onChange={setFaceValue}
                asset={asset}
                label="Face Value"
                placeholder="50,000.00"
                required
              />
            </div>
            <div className="min-w-0 space-y-1">
              <label
                htmlFor={assetId}
                className="block text-[10px] font-bold font-mono text-slate-500 uppercase tracking-wider"
              >
                Asset
              </label>
              <select
                id={assetId}
                value={asset}
                onChange={(event) => setAsset(event.target.value as AssetType)}
                className="w-full bg-[#080c10] border border-border rounded px-3 py-2.5 text-white text-xs font-mono min-h-[44px]"
              >
                {ASSET_OPTIONS.map((option) => (
                  <option key={option.value} value={option.value}>
                    {option.label}
                  </option>
                ))}
              </select>
            </div>
            <div className="min-w-0 space-y-1 sm:col-span-3">
              <label
                htmlFor={dueDateId}
                className="block text-[10px] font-bold font-mono text-slate-500 uppercase tracking-wider"
              >
                Due Date
              </label>
              <DatePicker
                id={dueDateId}
                aria-describedby={dueDateHelpId}
                value={dueDate}
                onChange={setDueDate}
                minDate={dueDateBounds.minDate}
                maxDate={dueDateBounds.maxDate}
              />
              <span
                id={dueDateHelpId}
                className="text-[10px] font-mono text-slate-500 block mt-1"
              >
                Select invoice maturity date ({MIN_INVOICE_LIFETIME_DAYS} to{" "}
                {maxLifetimeDays} days from today)
              </span>
            </div>
            <div className="min-w-0 space-y-1 sm:col-span-3">
              <label
                htmlFor={`${fieldId}-fingerprint`}
                className="block text-[10px] font-bold font-mono text-slate-500 uppercase tracking-wider"
              >
                Document Fingerprints
              </label>
              <input
                id={`${fieldId}-fingerprint`}
                type="text"
                placeholder="e.g. e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855 (SHA-256 document hash)"
                className="w-full bg-[#080c10] border border-border rounded px-3 py-2.5 text-white text-xs font-mono focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary transition-all min-h-[44px]"
                value={documentFingerprint}
                onChange={(event) => setDocumentFingerprint(event.target.value)}
                required
              />
            </div>
          </div>

          <div className="space-y-2 pt-2 border-t border-border/30">
            <div className="flex justify-between text-[10px] font-mono">
              <span className="text-slate-500 font-bold uppercase tracking-wider">
                Financing Cost
              </span>
              <span className="text-primary font-bold">
                {discountBps} bps ({(discountBps / 100).toFixed(2)}%) •{" "}
                {discountPaid.toLocaleString()} {asset}
              </span>
            </div>
            <input
              type="range"
              min="50"
              max="500"
              step="10"
              value={discountBps}
              onChange={(event) =>
                setDiscountBps(parseInt(event.target.value, 10))
              }
              aria-label="Financing Discount Rate"
              className="w-full accent-primary bg-slate-900 h-2 rounded cursor-pointer"
            />
            <div className="flex justify-between text-[9px] text-slate-600 font-mono">
              <span>0.5% (50 bps)</span>
              <span>5.0% (500 bps)</span>
            </div>
          </div>

          <div className="flex items-center gap-3 pt-2">
            <input
              type="checkbox"
              id="immediateList"
              className="rounded bg-[#080c10] border-border text-primary w-5 h-5"
              checked={immediateList}
              onChange={(event) => setImmediateList(event.target.checked)}
            />
            <label
              htmlFor="immediateList"
              className="text-xs font-mono text-slate-400 cursor-pointer select-none py-2"
            >
              List for immediate LP financing at creation
            </label>
          </div>

          {error && (
            <div
              role="alert"
              className="p-3 rounded bg-rose-500/10 border border-rose-500/20 text-rose-400 text-xs flex items-start gap-2"
            >
              <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" />
              <span className="font-mono">{error}</span>
            </div>
          )}
          <Button
            type="submit"
            className="w-full bg-primary hover:bg-primary/90 text-black font-bold uppercase tracking-wider text-xs rounded py-2.5 min-h-[44px]"
          >
            REVIEW FINANCING TERMS
          </Button>
        </form>
      ) : (
        <div className="space-y-4 font-mono text-xs">
          <div className="bg-[#080c10] border border-border p-4 rounded-lg space-y-2">
            <div className="flex justify-between">
              <span className="text-slate-500">Invoice Face Value:</span>
              <span className="text-white font-bold">
                {parsedValue.toLocaleString()} {asset}
              </span>
            </div>
            {immediateList && (
              <>
                <div className="flex justify-between text-rose-400">
                  <span>
                    Discount ({discountBps} bps /{" "}
                    {(discountBps / 100).toFixed(2)}%):
                  </span>
                  <span>
                    -{discountPaid.toLocaleString()} {asset}
                  </span>
                </div>
                <div className="border-t border-border/40 my-2 pt-2 flex justify-between text-emerald-400 font-bold">
                  <span>Net Payout Today:</span>
                  <span>
                    {payoutAmount.toLocaleString()} {asset}
                  </span>
                </div>
              </>
            )}
            <div className="flex justify-between">
              <span className="text-slate-500">Buyer:</span>
              <span className="text-white truncate max-w-[220px]">{buyer}</span>
            </div>
            <div className="flex justify-between">
              <span className="text-slate-500">Due Date:</span>
              <span className="text-white">{dueDate}</span>
            </div>
            <div className="flex justify-between">
              <span className="text-slate-500">Document Fingerprints:</span>
              <span className="text-white font-mono text-[10px] truncate max-w-[180px]">
                {documentFingerprint}
              </span>
            </div>
          </div>
          {error && (
            <div
              role="alert"
              className="p-3 rounded bg-rose-500/10 border border-rose-500/20 text-rose-400 text-xs flex items-start gap-2"
            >
              <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" />
              <span className="font-mono">{error}</span>
            </div>
          )}
          <div className="flex gap-3">
            <Button
              type="button"
              variant="outline"
              className="flex-1"
              disabled={isBusy}
              onClick={() => {
                setError(null);
                setStep(1);
              }}
            >
              BACK TO EDIT
            </Button>
            <Button
              type="button"
              data-testid="create-invoice-submit"
              className="flex-1 bg-primary hover:bg-primary/90 text-black font-bold uppercase tracking-wider text-xs rounded py-2.5 min-h-[44px]"
              disabled={isBusy}
              onClick={handleCreate}
            >
              {isListing
                ? "LISTING..."
                : isCreating
                  ? "CREATING..."
                  : "Create Invoice"}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
