package db

import (
	"context"
	"database/sql"
)

func GetLatestLedger(ctx context.Context, db *sql.DB) (int64, int64, error) {
	if db == nil {
		return 0, 0, nil
	}
	var networkLedger int64
	var indexedLedger int64

	err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(ledger), 0) FROM events").Scan(&indexedLedger)
	if err != nil {
		return 0, 0, err
	}

	err = db.QueryRowContext(ctx, "SELECT COALESCE(MAX(ledger), 0) FROM network_status").Scan(&networkLedger)
	if err != nil {
		networkLedger = indexedLedger
	}
	if networkLedger < indexedLedger {
		networkLedger = indexedLedger
	}
	return networkLedger, indexedLedger, nil
}
