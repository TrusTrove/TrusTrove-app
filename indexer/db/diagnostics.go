package db

import (
	"context"
	"time"
)

func (db *Queries) Ping(ctx context.Context) error {
	if db == nil || db.pool == nil {
		return nil
	}
	return db.pool.Ping(ctx)
}

func (db *Queries) GetLastProcessedLedger(ctx context.Context) (uint64, error) {
	if db == nil || db.pool == nil {
		return 0, nil
	}
	var ledger uint64
	err := db.pool.QueryRow(ctx, "SELECT COALESCE(MAX(ledger), 0) FROM indexer_state").Scan(&ledger)
	if err != nil {
		return 0, err
	}
	return ledger, nil
}

func (db *Queries) GetQueueAgeSeconds(ctx context.Context) (int64, error) {
	if db == nil || db.pool == nil {
		return 0, nil
	}
	var maxTime time.Time
	err := db.pool.QueryRow(ctx, "SELECT COALESCE(MAX(created_at), NOW()) FROM event_queue").Scan(&maxTime)
	if err != nil {
		return 0, err
	}
	return int64(time.Since(maxTime).Seconds()), nil
}
