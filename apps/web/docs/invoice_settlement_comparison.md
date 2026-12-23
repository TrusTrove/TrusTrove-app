# Invoice settlement comparison

The invoice detail page (`/invoice/[invoiceId]`) has a **Settlement: Expected vs
Actual** card that compares the agreed terms with what has happened so far.

| Value      | Source                                                                                                       |
| ---------- | ------------------------------------------------------------------------------------------------------------ |
| Face Value | The invoice face value.                                                                                      |
| Advance    | The funded amount once the invoice is funded; before that, face value minus the expected discount.           |
| Discount   | Face value minus the funded amount once funded; before that, the agreed `discountBps` applied to face value. |
| Repayment  | Face value, settled when the invoice is `Repaid`, pending otherwise, and not repaid if `Defaulted`.          |
| Refund     | The indexer records no refund amount: none once `Repaid`, pending before that.                               |

All arithmetic uses `bigint` stroops (`lib/invoiceSettlement.ts`), so advance
plus discount always equals the face value exactly. Every value that is still
expected carries a "Pending ..." label.
