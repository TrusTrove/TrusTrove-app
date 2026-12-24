package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// StatusReconcileResult reports how ReconcileInvoiceStatusChanged handled an
// incoming invoice_status_changed event.
type StatusReconcileResult struct {
	Applied          bool
	FromMismatch     bool
	PreviousStatus   string
	PreviousRevision int64
}

// IsAllowedPersistedInvoiceStatus reports whether status belongs to the
// lifecycle domain enforced by invoices_status_check.
func IsAllowedPersistedInvoiceStatus(status string) bool {
	switch status {
	case "Created", "Listed", "Funded", "Active", "Confirmed", "Repaid", "Defaulted":
		return true
	default:
		return false
	}
}

// ReconcileInvoiceStatusChanged applies targetStatus and revision monotonically:
// updates happen only when revision > stored status_revision. Stale or
// duplicate revisions leave the row untouched and return Applied=false.
func ReconcileInvoiceStatusChanged(
	ctx context.Context,
	q Querier,
	id, expectedFrom, targetStatus string,
	revision int64,
) (StatusReconcileResult, error) {
	if revision <= 0 {
		return StatusReconcileResult{}, fmt.Errorf("queries: reconcile invoice status: revision must be positive, got %d", revision)
	}
	if !IsAllowedPersistedInvoiceStatus(targetStatus) {
		return StatusReconcileResult{}, fmt.Errorf("queries: reconcile invoice status: %w: unsupported target status %q", ErrInvalidInvoiceTransition, targetStatus)
	}

	var storedStatus string
	var storedRevision int64
	err := q.QueryRow(
		ctx,
		`SELECT status, status_revision FROM invoices WHERE id = $1 FOR UPDATE`,
		id,
	).Scan(&storedStatus, &storedRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusReconcileResult{}, fmt.Errorf("queries: reconcile invoice status: %w: %s", ErrInvoiceNotFound, id)
	}
	if err != nil {
		return StatusReconcileResult{}, fmt.Errorf("queries: reconcile invoice status: load invoice %s: %w", id, err)
	}

	res := StatusReconcileResult{
		PreviousStatus:   storedStatus,
		PreviousRevision: storedRevision,
	}
	if revision <= storedRevision {
		return res, nil
	}

	res.FromMismatch = expectedFrom != storedStatus
	tag, err := q.Exec(
		ctx,
		`UPDATE invoices SET status = $1, status_revision = $2 WHERE id = $3 AND status_revision < $2`,
		targetStatus,
		revision,
		id,
	)
	if err != nil {
		return StatusReconcileResult{}, fmt.Errorf("queries: reconcile invoice status: update invoice %s: %w", id, err)
	}
	res.Applied = tag.RowsAffected() > 0
	return res, nil
}
