package db

import (
	"context"
	"encoding/json"
	"fmt"
)

// RecordFailedEvent persists an event that cannot be handled because its
// payload is permanently invalid.
func RecordFailedEvent(ctx context.Context, eventID, contractID string, ledger int32, topic []string, value, errorText string) error {
	if Pool == nil {
		return fmt.Errorf("db: record failed event: database pool not initialized")
	}

	rawTopic, err := json.Marshal(topic)
	if err != nil {
		return fmt.Errorf("db: record failed event: marshal topic: %w", err)
	}

	_, err = Pool.Exec(ctx, `
		INSERT INTO failed_events (event_id, contract_id, ledger, raw_topic, raw_value, error_text)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6)
		ON CONFLICT (event_id) DO UPDATE
		SET contract_id = EXCLUDED.contract_id,
		    ledger = EXCLUDED.ledger,
		    raw_topic = EXCLUDED.raw_topic,
		    raw_value = EXCLUDED.raw_value,
		    error_text = EXCLUDED.error_text,
		    attempts = failed_events.attempts + 1
	`, eventID, contractID, ledger, string(rawTopic), value, errorText)
	if err != nil {
		return fmt.Errorf("db: record failed event %s: %w", eventID, err)
	}
	return nil
}
