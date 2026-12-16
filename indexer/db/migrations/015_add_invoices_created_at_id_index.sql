-- Supports keyset (cursor) pagination in GetInvoicesCursor (db/invoices.go):
-- ORDER BY created_at DESC, id DESC with a (created_at, id) < ($1, $2) bound.
CREATE INDEX IF NOT EXISTS idx_invoices_created_at_id ON invoices (created_at DESC, id DESC);
