package db

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrInvalidCursor is returned when a pagination cursor cannot be decoded.
var ErrInvalidCursor = errors.New("invalid cursor")

// InvoiceCursor is the position after which the next invoice page starts. It
// mirrors the list sort key (created_at DESC, id DESC): the id breaks ties
// between invoices created in the same second, so traversal never repeats or
// skips rows that share a timestamp.
type InvoiceCursor struct {
	CreatedAt int64
	ID        string
}

// EncodeInvoiceCursor returns the opaque, URL-safe form of c.
func EncodeInvoiceCursor(c InvoiceCursor) string {
	raw := strconv.FormatInt(c.CreatedAt, 10) + ":" + c.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeInvoiceCursor parses a cursor produced by EncodeInvoiceCursor. Any
// malformed input yields an error wrapping ErrInvalidCursor.
func DecodeInvoiceCursor(s string) (InvoiceCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return InvoiceCursor{}, fmt.Errorf("%w: not valid base64url", ErrInvalidCursor)
	}
	createdAt, id, ok := strings.Cut(string(decoded), ":")
	if !ok || id == "" {
		return InvoiceCursor{}, fmt.Errorf("%w: missing sort key or id", ErrInvalidCursor)
	}
	ts, err := strconv.ParseInt(createdAt, 10, 64)
	if err != nil || ts < 0 {
		return InvoiceCursor{}, fmt.Errorf("%w: bad sort key", ErrInvalidCursor)
	}
	return InvoiceCursor{CreatedAt: ts, ID: id}, nil
}

// GetInvoicesCursor returns up to limit invoices matching the optional status
// and issuer filters, ordered by created_at DESC, id DESC and starting after
// the given cursor (nil for the first page). nextCursor is empty when there
// are no further rows. The keyset predicate is served by the
// (created_at DESC, id DESC) index from migration 015.
func GetInvoicesCursor(ctx context.Context, status, issuer string, after *InvoiceCursor, limit int) ([]*DbInvoice, string, error) {
	predicates := make([]string, 0, 3)
	args := make([]any, 0, 5)

	if status != "" {
		args = append(args, status)
		predicates = append(predicates, fmt.Sprintf("status = $%d", len(args)))
	}
	if issuer != "" {
		args = append(args, issuer)
		predicates = append(predicates, fmt.Sprintf("issuer = $%d", len(args)))
	}
	if after != nil {
		args = append(args, after.CreatedAt, after.ID)
		predicates = append(predicates, fmt.Sprintf("(created_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}

	whereClause := ""
	if len(predicates) > 0 {
		whereClause = " WHERE " + strings.Join(predicates, " AND ")
	}

	// Fetch one extra row to learn whether another page exists.
	args = append(args, limit+1)
	query := fmt.Sprintf(`
		SELECT
			id, issuer, buyer, face_value, discount_bps, funded_amount, due_date, status, created_at,
			funded_at, shipped_at, issuer_confirmed, buyer_confirmed, buyer_confirmed_at, repaid_at,
			attestation_agent_id, risk_score_bps, evidence_hash, attested_at
		FROM invoices%s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d
	`, whereClause, len(args))

	rows, err := Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("queries: get invoices by cursor: %w", err)
	}
	defer rows.Close()

	invoices := make([]*DbInvoice, 0, limit+1)
	for rows.Next() {
		var inv DbInvoice
		if err := rows.Scan(
			&inv.ID, &inv.Issuer, &inv.Buyer, &inv.FaceValue, &inv.DiscountBps, &inv.FundedAmount,
			&inv.DueDate, &inv.Status, &inv.CreatedAt, &inv.FundedAt, &inv.ShippedAt,
			&inv.IssuerConfirmed, &inv.BuyerConfirmed, &inv.BuyerConfirmedAt, &inv.RepaidAt,
			&inv.AttestationAgentID, &inv.RiskScoreBps, &inv.EvidenceHash, &inv.AttestedAt,
		); err != nil {
			return nil, "", fmt.Errorf("queries: scan invoice: %w", err)
		}
		invoices = append(invoices, &inv)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("queries: iterate invoices: %w", err)
	}

	nextCursor := ""
	if len(invoices) > limit {
		invoices = invoices[:limit]
		last := invoices[limit-1]
		nextCursor = EncodeInvoiceCursor(InvoiceCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	return invoices, nextCursor, nil
}
