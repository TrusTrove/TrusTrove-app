-- Track the monotonic status revision emitted by invoice_status_changed
-- events so missed or out-of-order lifecycle transitions reconcile cleanly
-- without allowing stale events to regress persisted status (issue #1400).
ALTER TABLE invoices
    ADD COLUMN IF NOT EXISTS status_revision BIGINT NOT NULL DEFAULT 0;

ALTER TABLE invoices
    ADD CONSTRAINT invoices_status_revision_check
    CHECK (status_revision >= 0) NOT VALID;
ALTER TABLE invoices VALIDATE CONSTRAINT invoices_status_revision_check;
