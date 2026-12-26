-- Report invoices whose status is outside the documented lifecycle and make
-- sure the persisted status is constrained to it (issue #1264).
--
-- Migration 012 already added invoices_status_check. This migration is the
-- safety net for databases where that constraint is missing (for example one
-- that was dropped by hand): it logs every offending row so an operator can fix
-- it, re-adds the constraint NOT VALID so new writes are checked immediately,
-- and validates it only when no invalid rows exist, so it can never abort a
-- deploy because of old data.
DO $$
DECLARE
    invalid_count bigint;
    invalid_row   record;
BEGIN
    SELECT COUNT(*) INTO invalid_count
    FROM invoices
    WHERE status NOT IN ('Created', 'Listed', 'Funded', 'Active', 'Confirmed', 'Repaid', 'Defaulted');

    IF invalid_count > 0 THEN
        RAISE WARNING 'invoices: % row(s) have a status outside the documented lifecycle', invalid_count;
        FOR invalid_row IN
            SELECT id, status
            FROM invoices
            WHERE status NOT IN ('Created', 'Listed', 'Funded', 'Active', 'Confirmed', 'Repaid', 'Defaulted')
            ORDER BY id
            LIMIT 100
        LOOP
            RAISE WARNING 'invoices: invalid status % on invoice %', invalid_row.status, invalid_row.id;
        END LOOP;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'invoices_status_check' AND conrelid = 'invoices'::regclass
    ) THEN
        ALTER TABLE invoices ADD CONSTRAINT invoices_status_check
            CHECK (status IN ('Created', 'Listed', 'Funded', 'Active', 'Confirmed', 'Repaid', 'Defaulted')) NOT VALID;
    END IF;

    IF invalid_count = 0 THEN
        ALTER TABLE invoices VALIDATE CONSTRAINT invoices_status_check;
    END IF;
END
$$;