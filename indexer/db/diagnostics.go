package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func GetLastProcessedLedger(ctx context.Context, pool *pgxpool.Pool) (uint64, error) {
	if pool == nil {
		return 0, nil
	}
	var ledger uint64
	err := pool.QueryRow(ctx, "SELECT COALESCE(MAX(ledger), 0) FROM indexer_state").Scan(&ledger)
	if err != nil {
		return 0, err
	}
	return ledger, nil
}

func GetQueueAgeSeconds(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	if pool == nil {
		return 0, nil
	}
	var maxTime time.Time
	err := pool.QueryRow(ctx, "SELECT COALESCE(MAX(created_at), NOW()) FROM event_queue").Scan(&maxTime)
	if err != nil {
		return 0, err
	}
	return int64(time.Since(maxTime).Seconds()), nil
}
