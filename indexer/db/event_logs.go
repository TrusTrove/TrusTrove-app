package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)


// EventLog represents an indexed contract event with full provenance.
type EventLog struct {
	ID               int64           `json:"id"`
	NetworkPassphrase string          `json:"network_passphrase"`
	ContractID       string          `json:"contract_id"`
	Ledger           uint32          `json:"ledger"`
	LedgerClosedAt    int64           `json:"ledger_closed_at"`
	TxHash           string          `json:"tx_hash"`
	EventID          string          `json:"event_id"`
	EventType         string          `json:"event_type"`
	Topics           json.RawMessage `json:"topics"`
	Data              json.RawMessage `json:"data"`
	Value             json.RawMessage `json:"value,omitempty"`
}
// EventLog represents an indexed contract event with full provenance.
// EventLog defined in event_logs.go
// InsertEventLog inserts a new event log into the database.
func InsertEventLog(ctx context.Context, db *sql.DB, e *EventLog) error {
	query := `
		INSERT INTO event_logs (network_passphrase, contract_id, ledger, tx_hash, event_id, topics, value)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`
	err := db.QueryRowContext(ctx, query,
		e.NetworkPassphrase,
		e.ContractID,
		e.Ledger,
		e.TxHash,
		e.EventID,
		e.Topics,
		e.Value,
	).Scan(&e.ID)
	if err != nil {
		return fmt.Errorf("failed to insert event log: %w", err)
	}
	return nil
}
