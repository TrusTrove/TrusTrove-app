CREATE TABLE IF NOT EXISTS failed_events (
    event_id VARCHAR(128) PRIMARY KEY,
    contract_id VARCHAR(56) NOT NULL,
    ledger INTEGER NOT NULL,
    raw_topic JSONB NOT NULL,
    raw_value TEXT NOT NULL,
    error_text TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
