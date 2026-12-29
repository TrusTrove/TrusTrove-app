package db

import (
	"context"
	"fmt"
)

func RecordFailedEvent(ctx context.Context, eventID, contractID string, ledger int32, topic []string, value, failure string) error {
	if Pool == nil {
		return fmt.Errorf("db: failed events: database pool not initialized")
	}

	_, err := Pool.Exec(ctx, `
		INSERT INTO failed_events (event_id, contract_id, ledger, topic, value, error)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (event_id) DO UPDATE SET
			contract_id = EXCLUDED.contract_id,
			ledger = EXCLUDED.ledger,
			topic = EXCLUDED.topic,
			value = EXCLUDED.value,
			error = EXCLUDED.error,
			attempts = failed_events.attempts + 1
	`, eventID, contractID, ledger, topic, value, failure)
	if err != nil {
		return fmt.Errorf("db: record failed event %s: %w", eventID, err)
	}
	return nil
}

func CountFailedEvents(ctx context.Context) (int64, error) {
	if Pool == nil {
		return 0, fmt.Errorf("db: failed events: database pool not initialized")
	}

	var count int64
	if err := Pool.QueryRow(ctx, `SELECT COUNT(*) FROM failed_events`).Scan(&count); err != nil {
		return 0, fmt.Errorf("db: count failed events: %w", err)
	}
	return count, nil
}
