-- Ledger ranges the indexer has fully processed (issue #1270). Ranges are kept
-- merged, so a hole between two consecutive rows is a gap in indexed history.
CREATE TABLE IF NOT EXISTS indexer_ledger_ranges (
    start_ledger INTEGER PRIMARY KEY,
    end_ledger   INTEGER NOT NULL,
    CONSTRAINT indexer_ledger_ranges_order CHECK (start_ledger > 0 AND end_ledger >= start_ledger)
);
