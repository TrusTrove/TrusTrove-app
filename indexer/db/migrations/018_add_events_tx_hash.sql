ALTER TABLE events_log
    ADD COLUMN IF NOT EXISTS tx_hash VARCHAR(64);

CREATE INDEX IF NOT EXISTS idx_events_log_tx_hash
    ON events_log (tx_hash)
    WHERE tx_hash IS NOT NULL AND tx_hash <> '';
