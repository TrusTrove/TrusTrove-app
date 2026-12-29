package db

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type DbInvoice struct {
	ID                   string  `json:"id"`
	Issuer               string  `json:"issuer"`
	Buyer                string  `json:"buyer"`
	FaceValue            string  `json:"face_value"` // BigInt represented as string for JSON/SQL numeric safety
	DiscountBps          int     `json:"discount_bps"`
	FundedAmount         string  `json:"funded_amount"`
	FundingAsset         string  `json:"funding_asset"`
	DueDate              int64   `json:"due_date"`
	Status               string  `json:"status"`
	CreatedAt            int64   `json:"created_at"`
	FundedAt             *int64  `json:"funded_at"`
	ShippedAt            *int64  `json:"shipped_at"`
	IssuerConfirmed      bool    `json:"issuer_confirmed"`
	BuyerConfirmed       bool    `json:"buyer_confirmed"`
	BuyerConfirmedAt     *int64  `json:"buyer_confirmed_at"`
	RepaidAt             *int64  `json:"repaid_at"`
	AttestationAgentID   *string `json:"attestation_agent_id"`
	RiskScoreBps         *int    `json:"risk_score_bps"`
	EvidenceHash         *string `json:"evidence_hash"`
	AttestedAt           *int64  `json:"attested_at"`
	DeliveryEvidenceHash *string `json:"delivery_evidence_hash"`
	BuyerAcknowledgedAt  *int64  `json:"buyer_acknowledged_at"`
}

type DbPoolStats struct {
	TotalDeposits         string    `json:"total_deposits"`
	TotalFunded           string    `json:"total_funded"`
	AvailableLiquidity    string    `json:"available_liquidity"`
	UtilizationRateBps    int       `json:"utilization_rate_bps"`
	TotalYieldDistributed string    `json:"total_yield_distributed"`
	ActiveInvoiceCount    int       `json:"active_invoice_count"`
	TotalShares           string    `json:"total_shares"`
	UpdatedAt             time.Time `json:"updated_at"`
}

var (
	ErrInvoiceNotFound          = errors.New("invoice not found")
	ErrInvalidInvoiceTransition = errors.New("invalid invoice status transition")
)

func updateInvoice(ctx context.Context, q Querier, id, operation, targetStatus, query string, args ...any) error {
	tag, err := q.Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("queries: %s: %w", operation, err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}

	var currentStatus string
	err = q.QueryRow(ctx, `SELECT status FROM invoices WHERE id = $1`, id).Scan(&currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("queries: %s: %w: %s", operation, ErrInvoiceNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("queries: %s: inspect invoice after update: %w", operation, err)
	}

	return fmt.Errorf("queries: %s: %w: invoice %s is %q, cannot transition to %q", operation, ErrInvalidInvoiceTransition, id, currentStatus, targetStatus)
}

type ProtocolStats struct {
	TotalUSDCFinanced  string `json:"total_usdc_financed"`
	ActiveInvoiceCount int    `json:"active_invoice_count"`
	TotalInvoices      int    `json:"total_invoices"`
	TotalRepaid        int    `json:"total_repaid"`
	TotalDefaulted     int    `json:"total_defaulted"`
	AverageYieldBps    int    `json:"average_yield_bps"`
	PoolUtilizationBps int    `json:"pool_utilization_bps"`
	RegisteredIssuers  int    `json:"registered_issuers"`
}

type PartyHistory struct {
	Address           string   `json:"address"`
	TotalInvoices     int      `json:"totalInvoices"`
	RepaidInvoices    int      `json:"repaidInvoices"`
	DefaultedInvoices int      `json:"defaultedInvoices"`
	LateInvoices      int      `json:"lateInvoices"`
	AverageDaysLate   *float64 `json:"averageDaysLate"`
}

func StoreInvoiceDocumentHash(ctx context.Context, q Querier, invoiceID, documentHash string) error {
	const query = `
		INSERT INTO invoice_document_hashes (invoice_id, document_hash)
		VALUES ($1, $2)
		ON CONFLICT (invoice_id) DO UPDATE
		SET document_hash = EXCLUDED.document_hash
	`
	if _, err := q.Exec(ctx, query, invoiceID, documentHash); err != nil {
		return fmt.Errorf("queries: store invoice document hash: %w", err)
	}
	return nil
}

func GetInvoiceIDsByDocumentHash(ctx context.Context, q Querier, documentHash string) ([]string, error) {
	const query = `
		SELECT COALESCE(
			ARRAY_AGG(invoice_id ORDER BY created_at, invoice_id),
			ARRAY[]::VARCHAR[]
		)
		FROM invoice_document_hashes
		WHERE document_hash = $1
	`
	ids := make([]string, 0)
	if err := q.QueryRow(ctx, query, documentHash).Scan(&ids); err != nil {
		return nil, fmt.Errorf("queries: get invoice ids by document hash: %w", err)
	}
	return ids, nil
}

func GetPartyHistory(ctx context.Context, q Querier, address string, now int64) (*PartyHistory, error) {
	const query = `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE status = 'Repaid'),
			COUNT(*) FILTER (WHERE status = 'Defaulted'),
			COUNT(*) FILTER (
				WHERE due_date < $2
				  AND status NOT IN ('Repaid', 'Defaulted', 'Cancelled')
			),
			AVG(GREATEST(repaid_at - due_date, 0)::DOUBLE PRECISION / 86400.0)
				FILTER (WHERE status = 'Repaid' AND repaid_at IS NOT NULL)
		FROM invoices
		WHERE issuer = $1 OR buyer = $1
	`
	history := &PartyHistory{Address: address}
	if err := q.QueryRow(ctx, query, address, now).Scan(
		&history.TotalInvoices,
		&history.RepaidInvoices,
		&history.DefaultedInvoices,
		&history.LateInvoices,
		&history.AverageDaysLate,
	); err != nil {
		return nil, fmt.Errorf("queries: get party history: %w", err)
	}
	return history, nil
}

// GetProtocolStats returns the protocol-level aggregates served by GET /stats.
//
// Status literals must match the CapCase values the listener writes
// (Created, Listed, Funded, Active, Confirmed, Repaid, Defaulted); Postgres
// string comparison is case-sensitive. An invoice counts as "active" while
// capital is deployed and not yet returned: Funded, Active (shipped) and
// Confirmed (delivery confirmed, awaiting repayment). The financed total and
// average yield additionally include Repaid invoices.
//
// registered_issuers is registry adoption, not invoice participation: it counts
// the distinct accounts named by issuer_registered events in events_log. The
// invoices table only knows issuers that have created an invoice, so deriving
// the field from it under-reported registry registrations and over-reported
// issuers (issue #1085).
func GetProtocolStats(ctx context.Context) (*ProtocolStats, error) {
	return getProtocolStats(ctx, Pool)
}

func getProtocolStats(ctx context.Context, q Querier) (*ProtocolStats, error) {
	query := `
		SELECT
			COALESCE(SUM(funded_amount) FILTER (WHERE status IN ('Funded', 'Active', 'Confirmed', 'Repaid')), 0)::TEXT AS total_usdc_financed,
			COUNT(*) FILTER (WHERE status IN ('Funded', 'Active', 'Confirmed')) AS active_invoice_count,
			COUNT(*) AS total_invoices,
			COUNT(*) FILTER (WHERE status = 'Repaid') AS total_repaid,
			COUNT(*) FILTER (WHERE status = 'Defaulted') AS total_defaulted,
			COALESCE(AVG(discount_bps) FILTER (WHERE status IN ('Funded', 'Active', 'Confirmed', 'Repaid')), 0)::INTEGER AS average_yield_bps,
			COALESCE((SELECT utilization_rate_bps FROM pool_snapshots WHERE id = 1), 0) AS pool_utilization_bps,
			COALESCE((
				SELECT COUNT(DISTINCT data ->> 'address')
				FROM events_log
				WHERE event_type = 'issuer_registered'
				  AND COALESCE(data ->> 'address', '') <> ''
			), 0) AS registered_issuers
		FROM invoices
	`
	var stats ProtocolStats
	err := q.QueryRow(ctx, query).Scan(
		&stats.TotalUSDCFinanced,
		&stats.ActiveInvoiceCount,
		&stats.TotalInvoices,
		&stats.TotalRepaid,
		&stats.TotalDefaulted,
		&stats.AverageYieldBps,
		&stats.PoolUtilizationBps,
		&stats.RegisteredIssuers,
	)
	if err != nil {
		return nil, fmt.Errorf("queries: get protocol stats: %w", err)
	}
	return &stats, nil
}

// The Insert*/Update* invoice writers and LogEvent below take a Querier so
// callers can run them against the shared pool (db.Pool) for standalone
// statements, or against a pgx.Tx when several statements must commit or
// roll back together (see db.WithTx and the listener's event handling).

func InsertInvoice(ctx context.Context, q Querier, inv *DbInvoice) (bool, error) {
	if err := ValidateInvoiceAmounts(inv.FaceValue, inv.FundedAmount); err != nil {
		return false, fmt.Errorf("queries: insert invoice %s: %w", inv.ID, err)
	}
	query := `
		INSERT INTO invoices (
			id, issuer, buyer, face_value, discount_bps, funded_amount, due_date, status, created_at,
			funded_at, shipped_at, issuer_confirmed, buyer_confirmed, buyer_confirmed_at, repaid_at,
			attestation_agent_id, risk_score_bps, evidence_hash, attested_at,
			delivery_evidence_hash, buyer_acknowledged_at
		) VALUES (
			@id, @issuer, @buyer, @face_value, @discount_bps, @funded_amount, @due_date, @status, @created_at,
			@funded_at, @shipped_at, @issuer_confirmed, @buyer_confirmed, @buyer_confirmed_at, @repaid_at,
			@attestation_agent_id, @risk_score_bps, @evidence_hash, @attested_at,
			@delivery_evidence_hash, @buyer_acknowledged_at
		)
		ON CONFLICT (id) DO NOTHING
	`
	args := pgx.NamedArgs{
		"id":                     inv.ID,
		"issuer":                 inv.Issuer,
		"buyer":                  inv.Buyer,
		"face_value":             inv.FaceValue,
		"discount_bps":           inv.DiscountBps,
		"funded_amount":          inv.FundedAmount,
		"due_date":               inv.DueDate,
		"status":                 inv.Status,
		"created_at":             inv.CreatedAt,
		"funded_at":              inv.FundedAt,
		"shipped_at":             inv.ShippedAt,
		"issuer_confirmed":       inv.IssuerConfirmed,
		"buyer_confirmed":        inv.BuyerConfirmed,
		"buyer_confirmed_at":     inv.BuyerConfirmedAt,
		"repaid_at":              inv.RepaidAt,
		"attestation_agent_id":   inv.AttestationAgentID,
		"risk_score_bps":         inv.RiskScoreBps,
		"evidence_hash":          inv.EvidenceHash,
		"attested_at":            inv.AttestedAt,
		"delivery_evidence_hash": inv.DeliveryEvidenceHash,
		"buyer_acknowledged_at":  inv.BuyerAcknowledgedAt,
	}
	tag, err := q.Exec(ctx, query, args)
	if err != nil {
		return false, fmt.Errorf("queries: insert invoice: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func GetInvoiceByID(ctx context.Context, q Querier, id string) (*DbInvoice, error) {
	query := `
		SELECT id, issuer, buyer, face_value, discount_bps, funded_amount, funding_asset, due_date, status, created_at,
			funded_at, shipped_at, issuer_confirmed, buyer_confirmed, buyer_confirmed_at, repaid_at,
			attestation_agent_id, risk_score_bps, evidence_hash, attested_at,
			delivery_evidence_hash, buyer_acknowledged_at
		FROM invoices WHERE id = $1
	`
	var inv DbInvoice
	err := q.QueryRow(ctx, query, id).Scan(
		&inv.ID, &inv.Issuer, &inv.Buyer, &inv.FaceValue, &inv.DiscountBps, &inv.FundedAmount, &inv.FundingAsset,
		&inv.DueDate, &inv.Status, &inv.CreatedAt, &inv.FundedAt, &inv.ShippedAt,
		&inv.IssuerConfirmed, &inv.BuyerConfirmed, &inv.BuyerConfirmedAt, &inv.RepaidAt,
		&inv.AttestationAgentID, &inv.RiskScoreBps, &inv.EvidenceHash, &inv.AttestedAt,
		&inv.DeliveryEvidenceHash, &inv.BuyerAcknowledgedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("queries: get invoice by id: %w", err)
	}
	return &inv, nil
}

// GetInvoicesPage returns a page of invoices matching the optional status and
// issuer filters. It is GetInvoicesPageFiltered without an asset filter.
func GetInvoicesPage(ctx context.Context, status, issuer string, limit, offset int) ([]*DbInvoice, int, error) {
	return GetInvoicesPageFiltered(ctx, status, issuer, "", limit, offset)
}

func UpdateInvoiceListed(ctx context.Context, q Querier, id string, status string, discountBps int) error {
	query := `
		UPDATE invoices 
		SET status = $1, discount_bps = $2
		WHERE id = $3 AND status = 'Created'
	`
	return updateInvoice(ctx, q, id, "update invoice listed", "Listed", query, status, discountBps, id)
}

func UpdateInvoiceFunded(ctx context.Context, q Querier, id string, status string, fundedAmount string, fundedAt int64) error {
	if _, err := ParseInvoiceAmount("funded_amount", fundedAmount); err != nil {
		return fmt.Errorf("queries: update invoice funded %s: %w", id, err)
	}
	query := `
		UPDATE invoices 
		SET status = $1, funded_amount = $2, funded_at = $3
		WHERE id = $4 AND status = 'Listed'
	`
	return updateInvoice(ctx, q, id, "update invoice funded", "Funded", query, status, fundedAmount, fundedAt, id)
}

func UpdateInvoiceShipped(ctx context.Context, q Querier, id string, status string, shippedAt int64) error {
	query := `
		UPDATE invoices 
		SET status = $1, shipped_at = $2, issuer_confirmed = TRUE
		WHERE id = $3 AND status = 'Funded'
	`
	return updateInvoice(ctx, q, id, "update invoice shipped", "Active", query, status, shippedAt, id)
}

func UpdateInvoiceDeliveryConfirmed(ctx context.Context, q Querier, id string, status string, buyerConfirmedAt int64) error {
	query := `
		UPDATE invoices 
		SET status = $1, buyer_confirmed = TRUE, buyer_confirmed_at = $2
		WHERE id = $3 AND status = 'Active'
	`
	return updateInvoice(ctx, q, id, "update invoice delivery confirmed", "Confirmed", query, status, buyerConfirmedAt, id)
}

func UpdateInvoiceRepaid(ctx context.Context, q Querier, id string, status string, repaidAt int64) error {
	query := `
		UPDATE invoices 
		SET status = $1, repaid_at = $2
		WHERE id = $3 AND status = 'Confirmed'
	`
	return updateInvoice(ctx, q, id, "update invoice repaid", "Repaid", query, status, repaidAt, id)
}

func UpdateInvoiceStatus(ctx context.Context, q Querier, id string, status string) error {
	query := `
		UPDATE invoices 
		SET status = $1
		WHERE id = $2 AND status IN ('Funded', 'Active', 'Confirmed')
	`
	return updateInvoice(ctx, q, id, "update invoice status", "Defaulted", query, status, id)
}

func UpdateInvoiceAttestation(ctx context.Context, q Querier, invoiceID, agentID, evidenceHash string, riskScoreBps int, attestedAt int64) error {
	query := `
		UPDATE invoices 
		SET attestation_agent_id = $1, risk_score_bps = $2, evidence_hash = $3, attested_at = $4
		WHERE id = $5
	`
	tag, err := q.Exec(ctx, query, agentID, riskScoreBps, evidenceHash, attestedAt, invoiceID)
	if err != nil {
		return fmt.Errorf("queries: update invoice attestation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("queries: update invoice attestation: %w: %s", ErrInvoiceNotFound, invoiceID)
	}
	return nil
}

// UpdateInvoiceDeliveryEvidence stores the delivery evidence hash attached by
// the buyer or issuer after shipment.
func UpdateInvoiceDeliveryEvidence(ctx context.Context, q Querier, invoiceID, deliveryEvidenceHash string) error {
	query := `
		UPDATE invoices
		SET delivery_evidence_hash = $1
		WHERE id = $2
	`
	tag, err := q.Exec(ctx, query, deliveryEvidenceHash, invoiceID)
	if err != nil {
		return fmt.Errorf("queries: update invoice delivery evidence: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("queries: update invoice delivery evidence: %w: %s", ErrInvoiceNotFound, invoiceID)
	}
	return nil
}

// UpdateInvoiceBuyerAcknowledged records when the buyer acknowledged the
// invoice so the issuer could list it for financing.
func UpdateInvoiceBuyerAcknowledged(ctx context.Context, q Querier, invoiceID string, acknowledgedAt int64) error {
	query := `
		UPDATE invoices
		SET buyer_acknowledged_at = $1
		WHERE id = $2
	`
	tag, err := q.Exec(ctx, query, acknowledgedAt, invoiceID)
	if err != nil {
		return fmt.Errorf("queries: update invoice buyer acknowledged: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("queries: update invoice buyer acknowledged: %w: %s", ErrInvoiceNotFound, invoiceID)
	}
	return nil
}

func GetPoolStats(ctx context.Context) (*DbPoolStats, error) {
	query := `
		SELECT total_deposits, total_funded, available_liquidity, utilization_rate_bps, total_yield_distributed, active_invoice_count, total_shares, updated_at
		FROM pool_snapshots
		WHERE id = 1
	`
	row := Pool.QueryRow(ctx, query)
	var stats DbPoolStats
	err := row.Scan(
		&stats.TotalDeposits, &stats.TotalFunded, &stats.AvailableLiquidity,
		&stats.UtilizationRateBps, &stats.TotalYieldDistributed, &stats.ActiveInvoiceCount,
		&stats.TotalShares, &stats.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("queries: get pool stats: %w", err)
	}
	return &stats, nil
}

func UpdatePoolStats(ctx context.Context, stats *DbPoolStats) error {
	query := `
		UPDATE pool_snapshots
		SET total_deposits = @total_deposits,
		    total_funded = @total_funded,
		    available_liquidity = @available_liquidity,
		    utilization_rate_bps = @utilization_rate_bps,
		    total_yield_distributed = @total_yield_distributed,
		    active_invoice_count = @active_invoice_count,
		    total_shares = @total_shares,
		updated_at = CURRENT_TIMESTAMP
		WHERE id = 1
	`
	args := pgx.NamedArgs{
		"total_deposits":          stats.TotalDeposits,
		"total_funded":            stats.TotalFunded,
		"available_liquidity":     stats.AvailableLiquidity,
		"utilization_rate_bps":    stats.UtilizationRateBps,
		"total_yield_distributed": stats.TotalYieldDistributed,
		"active_invoice_count":    stats.ActiveInvoiceCount,
		"total_shares":            stats.TotalShares,
	}
	_, err := Pool.Exec(ctx, query, args)
	if err != nil {
		return fmt.Errorf("queries: update pool stats: %w", err)
	}
	if err := insertPoolSnapshotHistory(ctx, stats); err != nil {
		return err
	}
	// Deterministic daily snapshot (UTC) from latest known state; reruns overwrite same day/asset.
	return UpsertDailyPoolSnapshots(ctx, Pool, time.Now().UTC())
}

type DbPoolSnapshotHistory struct {
	RecordedAt            int64  `json:"recorded_at"`
	TotalDeposits         string `json:"total_deposits"`
	TotalFunded           string `json:"total_funded"`
	AvailableLiquidity    string `json:"available_liquidity"`
	UtilizationRateBps    int    `json:"utilization_rate_bps"`
	TotalYieldDistributed string `json:"total_yield_distributed"`
	ActiveInvoiceCount    int    `json:"active_invoice_count"`
	TotalShares           string `json:"total_shares"`
}

func insertPoolSnapshotHistory(ctx context.Context, stats *DbPoolStats) error {
	query := `
		INSERT INTO pool_snapshot_history
		    (recorded_at, total_deposits, total_funded, available_liquidity,
		     utilization_rate_bps, total_yield_distributed, active_invoice_count, total_shares)
		VALUES (EXTRACT(EPOCH FROM CURRENT_TIMESTAMP)::BIGINT, @total_deposits, @total_funded,
		        @available_liquidity, @utilization_rate_bps, @total_yield_distributed,
		        @active_invoice_count, @total_shares)
	`
	args := pgx.NamedArgs{
		"total_deposits":          stats.TotalDeposits,
		"total_funded":            stats.TotalFunded,
		"available_liquidity":     stats.AvailableLiquidity,
		"utilization_rate_bps":    stats.UtilizationRateBps,
		"total_yield_distributed": stats.TotalYieldDistributed,
		"active_invoice_count":    stats.ActiveInvoiceCount,
		"total_shares":            stats.TotalShares,
	}
	if _, err := Pool.Exec(ctx, query, args); err != nil {
		return fmt.Errorf("queries: insert pool snapshot history: %w", err)
	}
	return nil
}

type PoolExposureByIssuer struct {
	Issuer          string `json:"issuer"`
	ActivePrincipal string `json:"active_principal"`
	InvoiceCount    int    `json:"invoice_count"`
	ShareOfTotalBps int64  `json:"share_of_total_bps"`
}

// GetActivePoolExposureByIssuer aggregates currently active funded invoices by issuer.
// Active exposure includes Funded, Active, and Confirmed invoices (capital deployed, not yet returned).
func GetActivePoolExposureByIssuer(ctx context.Context) ([]*PoolExposureByIssuer, error) {
	const query = `
		WITH per_issuer AS (
			SELECT
				issuer,
				COALESCE(SUM(funded_amount), 0)::numeric AS active_principal,
				COUNT(*)::int AS invoice_count
			FROM invoices
			WHERE status IN ('Funded', 'Active', 'Confirmed')
			GROUP BY issuer
		), totals AS (
			SELECT COALESCE(SUM(active_principal), 0)::numeric AS total_principal FROM per_issuer
		)
		SELECT
			p.issuer,
			p.active_principal::text,
			p.invoice_count,
			CASE WHEN t.total_principal = 0 THEN 0
				 ELSE FLOOR((p.active_principal * 10000) / t.total_principal)::bigint
			END AS share_of_total_bps
		FROM per_issuer p
		CROSS JOIN totals t
		ORDER BY p.active_principal DESC, p.issuer ASC`
	rows, err := Pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("queries: get active pool exposure by issuer: %w", err)
	}
	defer rows.Close()
	out := make([]*PoolExposureByIssuer, 0)
	for rows.Next() {
		var row PoolExposureByIssuer
		if err := rows.Scan(&row.Issuer, &row.ActivePrincipal, &row.InvoiceCount, &row.ShareOfTotalBps); err != nil {
			return nil, fmt.Errorf("queries: scan active pool exposure by issuer: %w", err)
		}
		out = append(out, &row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate active pool exposure by issuer: %w", err)
	}
	return out, nil
}

func GetPoolSnapshotHistory(ctx context.Context, limit int) ([]*DbPoolSnapshotHistory, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `
		SELECT recorded_at, total_deposits, total_funded, available_liquidity,
		       utilization_rate_bps, total_yield_distributed, active_invoice_count, total_shares
		FROM pool_snapshot_history
		ORDER BY recorded_at DESC
		LIMIT $1
	`
	rows, err := Pool.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("queries: get pool snapshot history: %w", err)
	}
	defer rows.Close()

	history := []*DbPoolSnapshotHistory{}
	for rows.Next() {
		var h DbPoolSnapshotHistory
		if err := rows.Scan(&h.RecordedAt, &h.TotalDeposits, &h.TotalFunded,
			&h.AvailableLiquidity, &h.UtilizationRateBps, &h.TotalYieldDistributed,
			&h.ActiveInvoiceCount, &h.TotalShares); err != nil {
			return nil, fmt.Errorf("queries: scan pool snapshot history: %w", err)
		}
		history = append(history, &h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate pool snapshot history: %w", err)
	}
	return history, nil
}

func LogEvent(ctx context.Context, q Querier, eventID, contractID string, ledger int32, ledgerClosedAt int64, eventType string, data interface{}) error {
	return LogEventWithTxHash(ctx, q, eventID, "", contractID, ledger, ledgerClosedAt, eventType, data)
}

func LogEventWithTxHash(ctx context.Context, q Querier, eventID, txHash, contractID string, ledger int32, ledgerClosedAt int64, eventType string, data interface{}) error {
	dataBytes, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("queries: log event: marshal data: %w", err)
	}

	query := `
		INSERT INTO events_log (event_id, tx_hash, contract_id, ledger, ledger_closed_at, event_type, data)
		VALUES ($1, NULLIF($2, ''), $3, $4, $5, $6, $7)
		ON CONFLICT (event_id) DO UPDATE
		SET tx_hash = COALESCE(events_log.tx_hash, EXCLUDED.tx_hash)
	`
	_, err = q.Exec(ctx, query, eventID, txHash, contractID, ledger, ledgerClosedAt, eventType, dataBytes)
	if err != nil {
		return fmt.Errorf("queries: log event: %w", err)
	}
	return nil
}

func GetEventsByTxHash(ctx context.Context, txHash string) ([]*EventLog, error) {
	const query = `
		SELECT e.id, e.event_id, COALESCE(e.tx_hash, ''), e.contract_id, e.ledger, e.ledger_closed_at,
		       e.event_type, e.data, COALESCE(i.issuer, '')
		FROM events_log e
		LEFT JOIN invoices i ON i.id = e.data ->> 'invoice_id'
		WHERE e.tx_hash = $1
		ORDER BY e.ledger ASC, e.id ASC
	`
	rows, err := Pool.Query(ctx, query, txHash)
	if err != nil {
		return nil, fmt.Errorf("queries: get events by tx hash: %w", err)
	}
	defer rows.Close()

	var events []*EventLog
	for rows.Next() {
		var ev EventLog
		if err := rows.Scan(&ev.ID, &ev.EventID, &ev.TxHash, &ev.ContractID, &ev.Ledger, &ev.LedgerClosedAt, &ev.EventType, &ev.Data, &ev.InvoiceIssuer); err != nil {
			return nil, fmt.Errorf("queries: scan event by tx hash: %w", err)
		}
		events = append(events, &ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate events by tx hash: %w", err)
	}
	return events, nil
}

// AreEventsProcessed returns the event IDs from ids that have already been
// recorded. It deliberately performs one query for the whole polling batch.
func AreEventsProcessed(ctx context.Context, ids []string) (map[string]bool, error) {
	processed := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return processed, nil
	}

	rows, err := Pool.Query(ctx, `
		SELECT event_id FROM events_log WHERE event_id = ANY($1)
		UNION
		SELECT event_id FROM failed_events WHERE event_id = ANY($1)
	`, ids)
	if err != nil {
		return nil, fmt.Errorf("queries: check processed events: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("queries: scan processed event: %w", err)
		}
		processed[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate processed events: %w", err)
	}
	return processed, nil
}

func IsEventProcessed(ctx context.Context, id string) (bool, error) {
	processed, err := AreEventsProcessed(ctx, []string{id})
	if err != nil {
		return false, err
	}
	return processed[id], nil
}

type EventLog struct {
	// NetworkPassphrase identifies the Stellar network the event was indexed from.
	// It is stamped by the API layer, not stored per row.
	NetworkPassphrase string          `json:"network_passphrase,omitempty"`
	ID                int             `json:"id"`
	EventID           string          `json:"event_id"`
	TxHash            string          `json:"tx_hash,omitempty"`
	ContractID        string          `json:"contract_id"`
	Ledger            int32           `json:"ledger"`
	LedgerClosedAt    int64           `json:"ledger_closed_at"`
	EventType         string          `json:"event_type"`
	Data              json.RawMessage `json:"data"`
	// InvoiceIssuer is the issuer of the invoice the event refers to, resolved
	// from the invoices table. It is empty for events that are not about a
	// known invoice (pool and registry events).
	InvoiceIssuer string `json:"invoice_issuer,omitempty"`
}

// GetRecentEvents returns the most recent indexed events, newest first.
//
// events_log has no issuer column, so an issuer filter is resolved through the
// invoice the event refers to (issue #1115): only events whose
// data->>'invoice_id' belongs to an invoice issued by that account are
// returned. Passing an empty issuer keeps the previous protocol-wide behaviour.
// IndexerWatermark reports how far the indexer has advanced.
type IndexerWatermark struct {
	ProcessedLedger         int32  `json:"processed_ledger"`
	ProcessedLedgerClosedAt *int64 `json:"processed_ledger_closed_at,omitempty"`
}

// GetIndexerWatermark returns the latest processed ledger from the checkpoint and
// the best-known close time for that ledger (from events_log). The close time is
// nil when the ledger has not been observed in events yet.
func GetIndexerWatermark(ctx context.Context) (*IndexerWatermark, error) {
	if Pool == nil {
		return &IndexerWatermark{}, nil
	}
	ledger, err := GetCheckpoint(ctx)
	if err != nil {
		return nil, err
	}
	if ledger == 0 {
		// Backward-compatible fallback for pre-checkpoint rows.
		ledger, err = GetLatestProcessedLedger(ctx)
		if err != nil {
			return nil, err
		}
	}
	wm := &IndexerWatermark{ProcessedLedger: ledger}
	if ledger == 0 {
		return wm, nil
	}
	var closedAt int64
	err = Pool.QueryRow(ctx, `SELECT COALESCE(MAX(ledger_closed_at), 0) FROM events_log WHERE ledger = $1`, ledger).Scan(&closedAt)
	if err != nil {
		return nil, fmt.Errorf("queries: get watermark close time: %w", err)
	}
	if closedAt > 0 {
		wm.ProcessedLedgerClosedAt = &closedAt
	}
	return wm, nil
}

// EventCursor is an opaque keyset cursor for /events. Ordering matches the API:
// ledger_closed_at DESC, ledger DESC, id DESC.
type EventCursor struct {
	LedgerClosedAt int64  `json:"t"`
	Ledger         int32  `json:"l"`
	ID             int    `json:"i"`
	EventID        string `json:"e,omitempty"`
}

func EncodeEventCursor(c EventCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func DecodeEventCursor(s string) (EventCursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return EventCursor{}, fmt.Errorf("%w: not valid base64url", ErrInvalidCursor)
	}
	var c EventCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return EventCursor{}, fmt.Errorf("%w: malformed cursor", ErrInvalidCursor)
	}
	if c.LedgerClosedAt < 0 || c.Ledger < 0 || c.ID <= 0 {
		return EventCursor{}, fmt.Errorf("%w: missing cursor fields", ErrInvalidCursor)
	}
	return c, nil
}

func GetRecentEvents(ctx context.Context, limit int, issuer string) ([]*EventLog, error) {
	events, _, err := GetRecentEventsPage(ctx, limit, issuer, nil)
	return events, err
}

// GetRecentEventsPage returns up to limit events matching the optional issuer
// filter, ordered by ledger_closed_at DESC, ledger DESC, id DESC, starting
// after the given cursor. nextCursor is empty when there are no further rows.
func GetRecentEventsPage(ctx context.Context, limit int, issuer string, after *EventCursor) ([]*EventLog, string, error) {
	const selectColumns = `
		SELECT e.id, e.event_id, COALESCE(e.tx_hash,''), e.contract_id, e.ledger, e.ledger_closed_at,
		       e.event_type, e.data, COALESCE(i.issuer, '')`

	const baseJoin = `
		FROM events_log e
		LEFT JOIN invoices i ON i.id = e.data ->> 'invoice_id'`

	predicates := make([]string, 0, 2)
	args := make([]any, 0, 6)
	join := baseJoin
	if issuer != "" {
		join = `
		FROM events_log e
		JOIN invoices i ON i.id = e.data ->> 'invoice_id'`
		args = append(args, issuer)
		predicates = append(predicates, fmt.Sprintf("i.issuer = $%d", len(args)))
	}
	if after != nil {
		args = append(args, after.LedgerClosedAt, after.Ledger, after.ID)
		predicates = append(predicates, fmt.Sprintf("(e.ledger_closed_at, e.ledger, e.id) < ($%d, $%d, $%d)", len(args)-2, len(args)-1, len(args)))
	}
	where := ""
	if len(predicates) > 0 {
		where = " WHERE " + strings.Join(predicates, " AND ")
	}
	args = append(args, limit+1)
	query := selectColumns + join + where + fmt.Sprintf(" ORDER BY e.ledger_closed_at DESC, e.ledger DESC, e.id DESC LIMIT $%d", len(args))

	rows, err := Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("queries: get recent events: %w", err)
	}
	defer rows.Close()

	events := make([]*EventLog, 0, limit+1)
	for rows.Next() {
		var ev EventLog
		if err := rows.Scan(&ev.ID, &ev.EventID, &ev.TxHash, &ev.ContractID, &ev.Ledger, &ev.LedgerClosedAt, &ev.EventType, &ev.Data, &ev.InvoiceIssuer); err != nil {
			return nil, "", fmt.Errorf("queries: scan event: %w", err)
		}
		events = append(events, &ev)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("queries: iterate events: %w", err)
	}

	nextCursor := ""
	if len(events) > limit {
		events = events[:limit]
		last := events[limit-1]
		nextCursor = EncodeEventCursor(EventCursor{LedgerClosedAt: last.LedgerClosedAt, Ledger: last.Ledger, ID: last.ID, EventID: last.EventID})
	}
	return events, nextCursor, nil
}

// GetInvoiceEvents returns indexed events for a specific invoice, ordered by
// ledger_closed_at ASC, ledger ASC, id ASC. An unknown/no-event invoice returns
// an empty slice.
func GetInvoiceEvents(ctx context.Context, invoiceID string) ([]*EventLog, error) {
	const query = `
		SELECT e.id, e.event_id, COALESCE(e.tx_hash,''), e.contract_id, e.ledger, e.ledger_closed_at,
		       e.event_type, e.data, COALESCE(i.issuer, '')
		FROM events_log e
		LEFT JOIN invoices i ON i.id = e.data ->> 'invoice_id'
		WHERE e.data ->> 'invoice_id' = $1
		ORDER BY e.ledger_closed_at ASC, e.ledger ASC, e.id ASC`
	rows, err := Pool.Query(ctx, query, invoiceID)
	if err != nil {
		return nil, fmt.Errorf("queries: get invoice events: %w", err)
	}
	defer rows.Close()
	events := make([]*EventLog, 0)
	for rows.Next() {
		var ev EventLog
		if err := rows.Scan(&ev.ID, &ev.EventID, &ev.TxHash, &ev.ContractID, &ev.Ledger, &ev.LedgerClosedAt, &ev.EventType, &ev.Data, &ev.InvoiceIssuer); err != nil {
			return nil, fmt.Errorf("queries: scan invoice event: %w", err)
		}
		events = append(events, &ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate invoice events: %w", err)
	}
	return events, nil
}

func GetLatestProcessedLedger(ctx context.Context) (int32, error) {
	query := `SELECT COALESCE(MAX(ledger), 0) FROM events_log`
	var ledger int32
	err := Pool.QueryRow(ctx, query).Scan(&ledger)
	if err != nil {
		return 0, fmt.Errorf("queries: get latest processed ledger: %w", err)
	}
	return ledger, nil
}

func GetCheckpoint(ctx context.Context) (int32, error) {
	query := `SELECT value FROM indexer_checkpoint WHERE key = 'latest_processed_ledger'`
	var ledger int32
	err := Pool.QueryRow(ctx, query).Scan(&ledger)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, fmt.Errorf("queries: get checkpoint: %w", err)
	}
	return ledger, nil
}

func UpsertCheckpoint(ctx context.Context, ledger int32) error {
	query := `INSERT INTO indexer_checkpoint (key, value) VALUES ('latest_processed_ledger', $1)
	          ON CONFLICT (key) DO UPDATE SET value = $1`
	_, err := Pool.Exec(ctx, query, ledger)
	if err != nil {
		return fmt.Errorf("queries: upsert checkpoint: %w", err)
	}
	return nil
}

// GetFinalizedLedger returns the finalized ledger and header hash persisted
// next to the checkpoint, or zero values when none has been recorded yet.
func GetFinalizedLedger(ctx context.Context) (int32, string, error) {
	query := `SELECT COALESCE(finalized_ledger, 0), COALESCE(finalized_hash, '')
	          FROM indexer_checkpoint WHERE key = 'latest_processed_ledger'`
	var ledger int32
	var hash string
	err := Pool.QueryRow(ctx, query).Scan(&ledger, &hash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", nil
		}
		return 0, "", fmt.Errorf("queries: get finalized ledger: %w", err)
	}
	return ledger, hash, nil
}

// UpsertFinalizedLedger stores the finalized ledger and header hash next to the
// checkpoint so a reorg during downtime is detected on the next startup.
func UpsertFinalizedLedger(ctx context.Context, ledger int32, hash string) error {
	query := `INSERT INTO indexer_checkpoint (key, value, finalized_ledger, finalized_hash)
	          VALUES ('latest_processed_ledger', 0, $1, $2)
	          ON CONFLICT (key) DO UPDATE SET
	              finalized_ledger = EXCLUDED.finalized_ledger,
	              finalized_hash = EXCLUDED.finalized_hash`
	_, err := Pool.Exec(ctx, query, ledger, hash)
	if err != nil {
		return fmt.Errorf("queries: upsert finalized ledger: %w", err)
	}
	return nil
}

type DbPoolDailySnapshot struct {
	SnapshotDate          string `json:"snapshot_date"`
	Asset                 string `json:"asset"`
	TotalDeposits         string `json:"total_deposits"`
	TotalFunded           string `json:"total_funded"`
	AvailableLiquidity    string `json:"available_liquidity"`
	UtilizationRateBps    int    `json:"utilization_rate_bps"`
	TotalYieldDistributed string `json:"total_yield_distributed"`
	ActiveInvoiceCount    int    `json:"active_invoice_count"`
	TotalShares           string `json:"total_shares"`
	SourceRecordedAt      int64  `json:"source_recorded_at"`
}

func UpsertDailyPoolSnapshots(ctx context.Context, q Querier, asOf time.Time) error {
	day := asOf.UTC().Format("2006-01-02")
	// Global snapshot from latest pool state.
	_, err := q.Exec(ctx, `
		INSERT INTO pool_daily_snapshots (
			snapshot_date, asset, total_deposits, total_funded, available_liquidity,
			utilization_rate_bps, total_yield_distributed, active_invoice_count, total_shares, source_recorded_at, updated_at
		)
		SELECT $1::date, '', ps.total_deposits, ps.total_funded, ps.available_liquidity,
		       ps.utilization_rate_bps, ps.total_yield_distributed, ps.active_invoice_count, ps.total_shares,
		       EXTRACT(EPOCH FROM ps.updated_at)::BIGINT, CURRENT_TIMESTAMP
		FROM pool_snapshots ps WHERE ps.id = 1
		ON CONFLICT (snapshot_date, asset) DO UPDATE SET
			total_deposits = EXCLUDED.total_deposits,
			total_funded = EXCLUDED.total_funded,
			available_liquidity = EXCLUDED.available_liquidity,
			utilization_rate_bps = EXCLUDED.utilization_rate_bps,
			total_yield_distributed = EXCLUDED.total_yield_distributed,
			active_invoice_count = EXCLUDED.active_invoice_count,
			total_shares = EXCLUDED.total_shares,
			source_recorded_at = EXCLUDED.source_recorded_at,
			updated_at = CURRENT_TIMESTAMP
	`, day)
	if err != nil {
		return fmt.Errorf("queries: upsert daily pool snapshot: %w", err)
	}

	// Per-asset deterministic snapshots derived from latest known indexed invoice state.
	// Global row (asset='') is sourced from pool_snapshots above; per-asset rows capture
	// funded/active totals per funding asset. Gaps before initial indexing are not backfilled.
	_, err = q.Exec(ctx, `
		INSERT INTO pool_daily_snapshots (
			snapshot_date, asset, total_deposits, total_funded, available_liquidity,
			utilization_rate_bps, total_yield_distributed, active_invoice_count, total_shares, source_recorded_at, updated_at
		)
		SELECT $1::date,
		       COALESCE(funding_asset, ''),
		       0,
		       COALESCE(SUM(funded_amount) FILTER (WHERE status IN ('Funded','Active','Confirmed','Repaid')), 0),
		       0,
		       0,
		       0,
		       COUNT(*) FILTER (WHERE status IN ('Funded','Active','Confirmed'))::INT,
		       0,
		       EXTRACT(EPOCH FROM CURRENT_TIMESTAMP)::BIGINT,
		       CURRENT_TIMESTAMP
		FROM invoices
		WHERE COALESCE(funding_asset, '') <> ''
		GROUP BY COALESCE(funding_asset, '')
		ON CONFLICT (snapshot_date, asset) DO UPDATE SET
			total_funded = EXCLUDED.total_funded,
			active_invoice_count = EXCLUDED.active_invoice_count,
			source_recorded_at = EXCLUDED.source_recorded_at,
			updated_at = CURRENT_TIMESTAMP
	`, day)
	if err != nil {
		return fmt.Errorf("queries: upsert daily pool asset snapshots: %w", err)
	}
	return nil
}

func GetDailyPoolSnapshots(ctx context.Context, asset string, limit int) ([]*DbPoolDailySnapshot, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args := []any{limit}
	where := ""
	if asset != "" {
		args = append([]any{asset}, args...)
		where = "WHERE asset = $1"
		// limit becomes $2
	}
	query := fmt.Sprintf(`
		SELECT snapshot_date::text, asset, total_deposits, total_funded, available_liquidity,
		       utilization_rate_bps, total_yield_distributed, active_invoice_count, total_shares, source_recorded_at
		FROM pool_daily_snapshots
		%s
		ORDER BY snapshot_date DESC, asset ASC
		LIMIT $%d
	`, where, len(args))
	rows, err := Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("queries: get daily pool snapshots: %w", err)
	}
	defer rows.Close()
	out := make([]*DbPoolDailySnapshot, 0)
	for rows.Next() {
		var s DbPoolDailySnapshot
		if err := rows.Scan(&s.SnapshotDate, &s.Asset, &s.TotalDeposits, &s.TotalFunded, &s.AvailableLiquidity,
			&s.UtilizationRateBps, &s.TotalYieldDistributed, &s.ActiveInvoiceCount, &s.TotalShares, &s.SourceRecordedAt); err != nil {
			return nil, fmt.Errorf("queries: scan daily pool snapshot: %w", err)
		}
		out = append(out, &s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate daily pool snapshots: %w", err)
	}
	return out, nil
}
