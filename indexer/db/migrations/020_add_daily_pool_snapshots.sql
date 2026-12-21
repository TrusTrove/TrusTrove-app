CREATE TABLE IF NOT EXISTS pool_daily_snapshots (
    snapshot_date DATE NOT NULL,
    asset VARCHAR(56) NOT NULL DEFAULT '',
    total_deposits NUMERIC NOT NULL DEFAULT 0,
    total_funded NUMERIC NOT NULL DEFAULT 0,
    available_liquidity NUMERIC NOT NULL DEFAULT 0,
    utilization_rate_bps INTEGER NOT NULL DEFAULT 0,
    total_yield_distributed NUMERIC NOT NULL DEFAULT 0,
    active_invoice_count INTEGER NOT NULL DEFAULT 0,
    total_shares NUMERIC NOT NULL DEFAULT 0,
    source_recorded_at BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (snapshot_date, asset)
);
