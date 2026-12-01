# Invoice Settlement Comparison

## Overview

The `/invoice/[invoiceId]` detail view includes an **Expected vs. Actual Settlement** panel (`InvoiceSettlementComparison`) powered by `useInvoiceSettlement`. It shows how the agreed basis-point discount, pool advance, buyer repayment, and any refund affect issuer proceeds using exact `bigint` stroop arithmetic (10,000,000 stroops per unit).

## Tracked Items & Arithmetic

- **Face Value**: Locked on-chain at creation (`faceValue`).
- **Discount**: Expected discount fee rounds up to the nearest stroop (`ceil(faceValue * discountBps / 10,000)` via `fundedValueStroops`). Actual discount is `faceValue - fundedAmount` once funded.
- **Advance (Proceeds)**: Expected advance is `faceValue - expectedDiscount`; actual advance is `fundedAmount` once funded.
- **Repayment**: Expected repayment equals `faceValue`; actual repayment is `repaidAmount` (defaulting to `faceValue` when `status === "Repaid"`, or `0` when `Defaulted`).
- **Refund**: Expected refund is `0.00`. Actual refund equals an explicit `refundAmount` if recorded, or any repayment excess (`actualRepayment - faceValue`) when `actualRepayment > faceValue`.

Values not yet finalized by the lifecycle stage are explicitly labeled **Pending** (`Pending listing`, `Pending funding`, `Pending repayment`, or `Pending settlement`).

## User Interaction

- **Show / Hide calculation details**: Selecting **Show calculation details** toggles an expanded breakdown showing the agreed discount rate in basis points, the expected proceeds formula (`Face Value - Discount = Advance`), and the net proceeds variance.
