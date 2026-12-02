-- Supports GET /invoices?from=&to= (inclusive due-date window, issue #1233):
-- the existing (status, due_date) index cannot serve a due_date range without a
-- status filter, so a plain due_date index avoids a full-table scan.
CREATE INDEX IF NOT EXISTS idx_invoices_due_date ON invoices (due_date);

-- Supports GET /buyers/{address}/invoice-summary (issue #1234), which
-- aggregates a single buyer's invoices.
CREATE INDEX IF NOT EXISTS idx_invoices_buyer ON invoices (buyer);
