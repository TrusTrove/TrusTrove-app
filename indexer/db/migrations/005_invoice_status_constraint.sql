-- Migration to report/validate existing invalid invoice statuses and add check constraint
SELECT id, status FROM invoices WHERE status NOT IN ('Created', 'Listed', 'Funded', 'Active', 'Confirmed', 'Repaid', 'Defaulted');

ALTER TABLE invoices DROP CONSTRAINT IF EXISTS invoices_status_check;
ALTER TABLE invoices ADD CONSTRAINT invoices_status_check CHECK (status IN ('Created', 'Listed', 'Funded', 'Active', 'Confirmed', 'Repaid', 'Defaulted'));
