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

// GetInvoicesCursor returns up to limit invoices matching the optional status,
// issuer, funding asset and inclusive created_at range (from, to) filters,
// ordered by created_at DESC, id DESC and starting after the given cursor
// (nil for the first page). A zero from or to bound is ignored. nextCursor is
// empty when there are no further rows. The keyset predicate is served by the
// (created_at DESC, id DESC) index from migration 015.
func GetInvoicesCursor(ctx context.Context, status, issuer, asset string, from, to int64, after *InvoiceCursor, limit int) ([]*DbInvoice, string, error) {
	predicates := make([]string, 0, 5)
	args := make([]any, 0, 7)

	if status != "" {
		args = append(args, status)
		predicates = append(predicates, fmt.Sprintf("status = $%d", len(args)))
	}
	if issuer != "" {
		args = append(args, issuer)
		predicates = append(predicates, fmt.Sprintf("issuer = $%d", len(args)))
	}
	if asset != "" {
		args = append(args, asset)
		predicates = append(predicates, fmt.Sprintf("funding_asset = $%d", len(args)))
	}
	if from > 0 {
		args = append(args, from)
		predicates = append(predicates, fmt.Sprintf("created_at >= $%d", len(args)))
	}
	if to > 0 {
		args = append(args, to)
		predicates = append(predicates, fmt.Sprintf("created_at <= $%d", len(args)))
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
			id, issuer, buyer, face_value, discount_bps, funded_amount, funding_asset, due_date, status, created_at,
			funded_at, shipped_at, issuer_confirmed, buyer_confirmed, buyer_confirmed_at, repaid_at,
			attestation_agent_id, risk_score_bps, evidence_hash, attested_at,
			delivery_evidence_hash, buyer_acknowledged_at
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
			&inv.ID, &inv.Issuer, &inv.Buyer, &inv.FaceValue, &inv.DiscountBps, &inv.FundedAmount, &inv.FundingAsset,
			&inv.DueDate, &inv.Status, &inv.CreatedAt, &inv.FundedAt, &inv.ShippedAt,
			&inv.IssuerConfirmed, &inv.BuyerConfirmed, &inv.BuyerConfirmedAt, &inv.RepaidAt,
			&inv.AttestationAgentID, &inv.RiskScoreBps, &inv.EvidenceHash, &inv.AttestedAt,
			&inv.DeliveryEvidenceHash, &inv.BuyerAcknowledgedAt,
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

// GetInvoicesPageFiltered returns a page of invoices matching the optional
// status, issuer, and funding asset (exact asset contract ID) filters, along
// with the total number of matching rows so pagination reflects the filter.
func GetInvoicesPageFiltered(ctx context.Context, status, issuer, asset string, limit, offset int) ([]*DbInvoice, int, error) {
	if Pool == nil {
		return nil, 0, fmt.Errorf("database pool not initialized")
	}

	predicates := make([]string, 0, 3)
	filterArgs := make([]any, 0, 3)

	if status != "" {
		predicates = append(predicates, fmt.Sprintf("status = $%d", len(filterArgs)+1))
		filterArgs = append(filterArgs, status)
	}
	if issuer != "" {
		predicates = append(predicates, fmt.Sprintf("issuer = $%d", len(filterArgs)+1))
		filterArgs = append(filterArgs, issuer)
	}
	if asset != "" {
		predicates = append(predicates, fmt.Sprintf("funding_asset = $%d", len(filterArgs)+1))
		filterArgs = append(filterArgs, asset)
	}

	whereClause := ""
	if len(predicates) > 0 {
		whereClause = " WHERE " + strings.Join(predicates, " AND ")
	}

	countQuery := "SELECT COUNT(*) FROM invoices" + whereClause
	var total int
	if err := Pool.QueryRow(ctx, countQuery, filterArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("queries: count invoices: %w", err)
	}

	limitPlaceholder := len(filterArgs) + 1
	offsetPlaceholder := len(filterArgs) + 2
	query := fmt.Sprintf(`
		SELECT
			id, issuer, buyer, face_value, discount_bps, funded_amount, funding_asset, due_date, status, created_at,
			funded_at, shipped_at, issuer_confirmed, buyer_confirmed, buyer_confirmed_at, repaid_at,
			attestation_agent_id, risk_score_bps, evidence_hash, attested_at,
			delivery_evidence_hash, buyer_acknowledged_at
		FROM invoices%s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, limitPlaceholder, offsetPlaceholder)
	queryArgs := append(append([]any{}, filterArgs...), limit, offset)

	rows, err := Pool.Query(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("queries: get invoices: %w", err)
	}
	defer rows.Close()

	invoices := make([]*DbInvoice, 0)
	for rows.Next() {
		var inv DbInvoice
		if err := rows.Scan(
			&inv.ID, &inv.Issuer, &inv.Buyer, &inv.FaceValue, &inv.DiscountBps, &inv.FundedAmount, &inv.FundingAsset,
			&inv.DueDate, &inv.Status, &inv.CreatedAt, &inv.FundedAt, &inv.ShippedAt,
			&inv.IssuerConfirmed, &inv.BuyerConfirmed, &inv.BuyerConfirmedAt, &inv.RepaidAt,
			&inv.AttestationAgentID, &inv.RiskScoreBps, &inv.EvidenceHash, &inv.AttestedAt,
			&inv.DeliveryEvidenceHash, &inv.BuyerAcknowledgedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("queries: scan invoice: %w", err)
		}
		invoices = append(invoices, &inv)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("queries: iterate invoices: %w", err)
	}

	return invoices, total, nil
}

// GetInvoicesForIssuerExport returns all invoices for a specific issuer with optional filters.
// It is intentionally unpaginated for CSV export and orders rows deterministically.
func GetInvoicesForIssuerExport(ctx context.Context, issuer, status, asset string) ([]*DbInvoice, error) {
	if Pool == nil {
		return nil, fmt.Errorf("database pool not initialized")
	}
	if issuer == "" {
		return nil, fmt.Errorf("issuer is required")
	}
	predicates := []string{"issuer = $1"}
	args := []any{issuer}
	if status != "" {
		args = append(args, status)
		predicates = append(predicates, fmt.Sprintf("status = $%d", len(args)))
	}
	if asset != "" {
		args = append(args, asset)
		predicates = append(predicates, fmt.Sprintf("funding_asset = $%d", len(args)))
	}
	query := fmt.Sprintf(`
		SELECT
			id, issuer, buyer, face_value, discount_bps, funded_amount, due_date, status, created_at,
			funded_at, shipped_at, issuer_confirmed, buyer_confirmed, buyer_confirmed_at, repaid_at,
			attestation_agent_id, risk_score_bps, evidence_hash, attested_at,
			delivery_evidence_hash, buyer_acknowledged_at
		FROM invoices
		WHERE %s
		ORDER BY created_at DESC, id DESC
	`, strings.Join(predicates, " AND "))

	rows, err := Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("queries: export invoices: %w", err)
	}
	defer rows.Close()

	invoices := make([]*DbInvoice, 0)
	for rows.Next() {
		var inv DbInvoice
		if err := rows.Scan(
			&inv.ID, &inv.Issuer, &inv.Buyer, &inv.FaceValue, &inv.DiscountBps, &inv.FundedAmount,
			&inv.DueDate, &inv.Status, &inv.CreatedAt, &inv.FundedAt, &inv.ShippedAt,
			&inv.IssuerConfirmed, &inv.BuyerConfirmed, &inv.BuyerConfirmedAt, &inv.RepaidAt,
			&inv.AttestationAgentID, &inv.RiskScoreBps, &inv.EvidenceHash, &inv.AttestedAt,
			&inv.DeliveryEvidenceHash, &inv.BuyerAcknowledgedAt,
		); err != nil {
			return nil, fmt.Errorf("queries: scan export invoice: %w", err)
		}
		invoices = append(invoices, &inv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate export invoices: %w", err)
	}
	return invoices, nil
}
