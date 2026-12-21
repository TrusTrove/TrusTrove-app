package db

import (
	"context"
	"time"
)

func (q *Queries) Ping(ctx context.Context) error {
	if q == nil || q.db == nil {
		return nil
	}
	return q.db.Ping(ctx)
}

func (q *Queries) GetLastProcessedLedger(ctx context.Context) (uint64, error) {
	if q == nil || q.db == nil {
		return 0, nil
	}
	var ledger uint64
	err := q.db.QueryRow(ctx, "SELECT COALESCE(MAX(ledger), 0) FROM indexer_state").Scan(&ledger)
	if err != nil {
		return 0, err
	}
	return ledger, nil
}

func (q *Queries) GetQueueAgeSeconds(ctx context.Context) (int64, error) {
	if q == nil || q.db == nil {
		return 0, nil
	}
	var maxTime time.Time
	err := q.db.QueryRow(ctx, "SELECT COALESCE(MAX(created_at), NOW()) FROM event_queue").Scan(&maxTime)
	if err != nil {
		return 0, err
	}
	return int64(time.Since(maxTime).Seconds()), nil
}
