package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Client struct {
	Pool *pgxpool.Pool
}

func (db *Client) Ping(ctx context.Context) error {
	if db == nil || db.Pool == nil {
		return nil
	}
	return db.Pool.Ping(ctx)
}

func (db *Client) GetLastProcessedLedger(ctx context.Context) (uint64, error) {
	if db == nil || db.Pool == nil {
		return 0, nil
	}
	var ledger uint64
	err := db.Pool.QueryRow(ctx, "SELECT COALESCE(MAX(ledger), 0) FROM indexer_state").Scan(&ledger)
	if err != nil {
		return 0, err
	}
	return ledger, nil
}

func (db *Client) GetQueueAgeSeconds(ctx context.Context) (int64, error) {
	if db == nil || db.Pool == nil {
		return 0, nil
	}
	var maxTime time.Time
	err := db.Pool.QueryRow(ctx, "SELECT COALESCE(MAX(created_at), NOW()) FROM event_queue").Scan(&maxTime)
	if err != nil {
		return 0, err
	}
	return int64(time.Since(maxTime).Seconds()), nil
}
