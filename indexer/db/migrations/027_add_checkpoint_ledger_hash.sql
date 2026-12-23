-- Persist the latest finalized ledger and its header hash next to the listener
-- checkpoint so a reorg that happened while the listener was down is caught on
-- startup before indexing resumes (issue #1447).
ALTER TABLE indexer_checkpoint
    ADD COLUMN IF NOT EXISTS finalized_ledger INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS finalized_hash VARCHAR(64) NOT NULL DEFAULT '';
