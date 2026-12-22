-- Invoice amount integrity (issue #1265).
--
-- face_value and funded_amount are exact NUMERIC columns that mirror i128 token
-- amounts. 012 already requires 0 <= funded_amount <= face_value; this adds the
-- two remaining guarantees: amounts are whole numbers and never exceed the
-- largest value a Soroban token can represent (2^127 - 1).
--
-- Bad historical rows are reported BEFORE the constraints are activated: if any
-- row violates the new rules the migration stops with an error that lists the
-- count and the first offending invoice IDs, and nothing is changed. Fix or
-- remove those rows, then restart to re-run the migration.

DO $$
DECLARE
    max_amount CONSTANT NUMERIC := 170141183460469231731687303715884105727;
    bad_count  BIGINT;
    bad_ids    TEXT;
BEGIN
    SELECT count(*),
           string_agg(id::text, ', ' ORDER BY id) FILTER (WHERE rn <= 10)
      INTO bad_count, bad_ids
      FROM (
          SELECT id, row_number() OVER (ORDER BY id) AS rn
            FROM invoices
           WHERE face_value < 0 OR face_value > max_amount OR face_value <> trunc(face_value)
              OR funded_amount < 0 OR funded_amount > max_amount OR funded_amount <> trunc(funded_amount)
              OR funded_amount > face_value
      ) violations;

    IF bad_count > 0 THEN
        RAISE EXCEPTION 'invoice amount integrity: % invoice row(s) violate the amount rules (first ids: %); fix them before the constraints can be activated',
            bad_count, bad_ids;
    END IF;
END
$$;

ALTER TABLE invoices ADD CONSTRAINT invoices_face_value_range_check
    CHECK (face_value <= 170141183460469231731687303715884105727 AND face_value = trunc(face_value)) NOT VALID;
ALTER TABLE invoices VALIDATE CONSTRAINT invoices_face_value_range_check;

ALTER TABLE invoices ADD CONSTRAINT invoices_funded_amount_range_check
    CHECK (funded_amount <= 170141183460469231731687303715884105727 AND funded_amount = trunc(funded_amount)) NOT VALID;
ALTER TABLE invoices VALIDATE CONSTRAINT invoices_funded_amount_range_check;
