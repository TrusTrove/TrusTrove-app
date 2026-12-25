-- Track delivery evidence hashes and buyer listing acknowledgements.
-- Both fields are nullable because most invoices will not have them yet.
ALTER TABLE invoices
    ADD COLUMN IF NOT EXISTS delivery_evidence_hash VARCHAR(64),
    ADD COLUMN IF NOT EXISTS buyer_acknowledged_at BIGINT;
