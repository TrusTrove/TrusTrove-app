-- Durable state for bounded backfill runs (issue #1262). The backfill command
-- records the requested ledger range, how far it has progressed, the last error
-- and whether it finished, so operators can inspect a run through
-- GET /backfill/jobs/{id} instead of tailing process logs.
CREATE TABLE IF NOT EXISTS backfill_jobs (
    id             BIGSERIAL PRIMARY KEY,
    from_ledger    INTEGER NOT NULL,
    to_ledger      INTEGER NOT NULL,
    current_ledger INTEGER NOT NULL,
    status         TEXT NOT NULL DEFAULT 'running',
    last_error     TEXT,
    started_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at   TIMESTAMP,
    CONSTRAINT backfill_jobs_range_check CHECK (from_ledger > 0 AND to_ledger >= from_ledger),
    CONSTRAINT backfill_jobs_current_check CHECK (current_ledger >= from_ledger - 1 AND current_ledger <= to_ledger),
    CONSTRAINT backfill_jobs_status_check CHECK (status IN ('running', 'completed', 'failed'))
);
