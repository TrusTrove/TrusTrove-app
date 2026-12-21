package db

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

type AgingBucket struct {
	Label           string `json:"label"`
	MinDays         int    `json:"min_days"`
	MaxDays         *int   `json:"max_days,omitempty"`
	InvoiceCount    int    `json:"invoice_count"`
	OutstandingFace string `json:"outstanding_face_value"`
	OutstandingFund string `json:"outstanding_funded_amount"`
}

type ReceivablesAgingSummary struct {
	Issuer                    string        `json:"issuer"`
	AsOfUnix                  int64         `json:"as_of_unix"`
	Timezone                  string        `json:"timezone"`
	StatusFilter              []string      `json:"status_filter"`
	TotalInvoiceCount         int           `json:"total_invoice_count"`
	TotalOutstandingFaceValue string        `json:"total_outstanding_face_value"`
	TotalOutstandingFunded    string        `json:"total_outstanding_funded_amount"`
	Buckets                   []AgingBucket `json:"buckets"`
}

// GetIssuerReceivablesAging computes mutually exclusive aging buckets from a
// single DB snapshot. Aging is based on whole UTC days since due_date for
// outstanding invoices (Funded/Active/Confirmed). Future-due invoices are
// reported in "not_due".
func GetIssuerReceivablesAging(ctx context.Context, q Querier, issuer string, asOf int64) (*ReceivablesAgingSummary, error) {
	const query = `
WITH snapshot AS (
  SELECT
    id,
    due_date,
    face_value::numeric AS face_value_num,
    funded_amount::numeric AS funded_amount_num
  FROM invoices
  WHERE issuer = $1
    AND status IN ('Funded', 'Active', 'Confirmed')
), classified AS (
  SELECT
    CASE
      WHEN due_date > $2::bigint THEN 'not_due'
      WHEN GREATEST(0, FLOOR((($2::bigint - due_date) / 86400.0)))::int BETWEEN 0 AND 30 THEN '0_30'
      WHEN GREATEST(0, FLOOR((($2::bigint - due_date) / 86400.0)))::int BETWEEN 31 AND 60 THEN '31_60'
      WHEN GREATEST(0, FLOOR((($2::bigint - due_date) / 86400.0)))::int BETWEEN 61 AND 90 THEN '61_90'
      ELSE '90_plus'
    END AS bucket,
    face_value_num,
    funded_amount_num
  FROM snapshot
), agg AS (
  SELECT
    bucket,
    COUNT(*)::int AS invoice_count,
    COALESCE(SUM(face_value_num), 0)::text AS outstanding_face_value,
    COALESCE(SUM(funded_amount_num), 0)::text AS outstanding_funded_amount
  FROM classified
  GROUP BY bucket
)
SELECT bucket, invoice_count, outstanding_face_value, outstanding_funded_amount,
       COALESCE(SUM(invoice_count) OVER (), 0)::int AS total_invoice_count,
       COALESCE(SUM(outstanding_face_value::numeric) OVER (), 0)::text AS total_face_value,
       COALESCE(SUM(outstanding_funded_amount::numeric) OVER (), 0)::text AS total_funded_amount
FROM agg
`
	rows, err := q.Query(ctx, query, issuer, asOf)
	if err != nil {
		return nil, fmt.Errorf("queries: get issuer receivables aging: %w", err)
	}
	defer rows.Close()

	type agg struct {
		count int
		face  string
		fund  string
	}
	byBucket := map[string]agg{}
	totalCount := 0
	totalFace := "0"
	totalFund := "0"
	for rows.Next() {
		var b string
		var a agg
		if err := rows.Scan(&b, &a.count, &a.face, &a.fund, &totalCount, &totalFace, &totalFund); err != nil {
			return nil, fmt.Errorf("queries: scan issuer aging bucket: %w", err)
		}
		byBucket[b] = a
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate issuer aging buckets: %w", err)
	}

	max30, max60, max90 := 30, 60, 90
	defs := []struct {
		key   string
		label string
		min   int
		max   *int
	}{
		{key: "not_due", label: "Not due", min: 0, max: nil},
		{key: "0_30", label: "0-30 days past due", min: 0, max: &max30},
		{key: "31_60", label: "31-60 days past due", min: 31, max: &max60},
		{key: "61_90", label: "61-90 days past due", min: 61, max: &max90},
		{key: "90_plus", label: "90+ days past due", min: 91, max: nil},
	}

	out := &ReceivablesAgingSummary{
		Issuer:                    issuer,
		AsOfUnix:                  asOf,
		Timezone:                  "UTC",
		StatusFilter:              []string{"Funded", "Active", "Confirmed"},
		TotalInvoiceCount:         totalCount,
		TotalOutstandingFaceValue: totalFace,
		TotalOutstandingFunded:    totalFund,
		Buckets:                   make([]AgingBucket, 0, len(defs)),
	}
	if len(byBucket) == 0 {
		out.TotalInvoiceCount = 0
		out.TotalOutstandingFaceValue = "0"
		out.TotalOutstandingFunded = "0"
	}

	for _, d := range defs {
		a := byBucket[d.key]
		face := a.face
		fund := a.fund
		if face == "" {
			face = "0"
		}
		if fund == "" {
			fund = "0"
		}
		out.Buckets = append(out.Buckets, AgingBucket{
			Label:           d.label,
			MinDays:         d.min,
			MaxDays:         d.max,
			InvoiceCount:    a.count,
			OutstandingFace: face,
			OutstandingFund: fund,
		})
	}
	return out, nil
}

type BuyerExposure struct {
	Buyer                 string `json:"buyer"`
	ActiveFundedPrincipal string `json:"active_funded_principal"`
	InvoiceCount          int    `json:"invoice_count"`
	ShareBps              int    `json:"share_bps"`
}

type BuyerExposureResponse struct {
	AsOfUnix             int64           `json:"as_of_unix"`
	Timezone             string          `json:"timezone"`
	StatusFilter         []string        `json:"status_filter"`
	TotalFundedPrincipal string          `json:"total_funded_principal"`
	TotalInvoiceCount    int             `json:"total_invoice_count"`
	Buyers               []BuyerExposure `json:"buyers"`
}

// GetPoolExposureByBuyer aggregates active funded principal by buyer.
// Active exposure includes invoices that are currently funded/capital-deployed
// and excludes repaid, refunded, cancelled, and defaulted invoices.
func GetPoolExposureByBuyer(ctx context.Context, q Querier, asOf int64) (*BuyerExposureResponse, error) {
	const query = `
WITH active AS (
  SELECT buyer, funded_amount::numeric AS funded_amount_num
  FROM invoices
  WHERE status IN ('Funded', 'Active', 'Confirmed')
), totals AS (
  SELECT COALESCE(SUM(funded_amount_num), 0)::numeric AS total_funded,
         COUNT(*)::int AS total_count
  FROM active
)
SELECT a.buyer,
       COALESCE(SUM(a.funded_amount_num), 0)::text AS active_funded_principal,
       COUNT(*)::int AS invoice_count,
       CASE WHEN t.total_funded = 0 THEN 0
            ELSE FLOOR((SUM(a.funded_amount_num) * 10000 / t.total_funded))::int
       END AS share_bps
FROM active a
CROSS JOIN totals t
GROUP BY a.buyer, t.total_funded
ORDER BY SUM(a.funded_amount_num) DESC, a.buyer ASC
`
	rows, err := q.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("queries: get pool exposure by buyer: %w", err)
	}
	defer rows.Close()

	resp := &BuyerExposureResponse{
		AsOfUnix:             asOf,
		Timezone:             "UTC",
		StatusFilter:         []string{"Funded", "Active", "Confirmed"},
		TotalFundedPrincipal: "0",
		TotalInvoiceCount:    0,
		Buyers:               []BuyerExposure{},
	}
	for rows.Next() {
		var b BuyerExposure
		if err := rows.Scan(&b.Buyer, &b.ActiveFundedPrincipal, &b.InvoiceCount, &b.ShareBps); err != nil {
			return nil, fmt.Errorf("queries: scan buyer exposure: %w", err)
		}
		resp.Buyers = append(resp.Buyers, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate buyer exposure: %w", err)
	}

	const totalsQuery = `
SELECT COALESCE(SUM(funded_amount::numeric), 0)::text, COUNT(*)::int
FROM invoices
WHERE status IN ('Funded', 'Active', 'Confirmed')`
	if err := q.QueryRow(ctx, totalsQuery).Scan(&resp.TotalFundedPrincipal, &resp.TotalInvoiceCount); err != nil {
		return nil, fmt.Errorf("queries: get buyer exposure totals: %w", err)
	}
	// Adjust last share to absorb floor rounding drift so shares sum to 10000 when total > 0.
	if len(resp.Buyers) > 0 && resp.TotalFundedPrincipal != "0" {
		sum := 0
		for i := range resp.Buyers {
			if i < len(resp.Buyers)-1 {
				sum += resp.Buyers[i].ShareBps
			}
		}
		last := 10000 - sum
		if last < 0 {
			last = 0
		}
		resp.Buyers[len(resp.Buyers)-1].ShareBps = last
	}
	return resp, nil
}

type MaturityBucket struct {
	Label           string `json:"label"`
	MinDaysFromNow  *int   `json:"min_days_from_now,omitempty"`
	MaxDaysFromNow  *int   `json:"max_days_from_now,omitempty"`
	InvoiceCount    int    `json:"invoice_count"`
	OutstandingFund string `json:"outstanding_funded_amount"`
}

type MaturityLadderResponse struct {
	AsOfUnix                   int64            `json:"as_of_unix"`
	Timezone                   string           `json:"timezone"`
	StatusFilter               []string         `json:"status_filter"`
	TotalActiveFundedPrincipal string           `json:"total_active_funded_principal"`
	TotalInvoiceCount          int              `json:"total_invoice_count"`
	Buckets                    []MaturityBucket `json:"buckets"`
}

// GetPoolMaturityLadder aggregates funded principal into maturity bands based on
// due_date relative to asOf (UTC). Overdue is due_date < asOf.
func GetPoolMaturityLadder(ctx context.Context, q Querier, asOf int64) (*MaturityLadderResponse, error) {
	const query = `
WITH active AS (
  SELECT
    due_date,
    funded_amount::numeric AS funded_amount_num,
    FLOOR(((due_date - $1::bigint) / 86400.0))::int AS days_until_due
  FROM invoices
  WHERE status IN ('Funded', 'Active', 'Confirmed')
), classified AS (
  SELECT
    CASE
      WHEN due_date < $1::bigint THEN 'overdue'
      WHEN FLOOR(((due_date - $1::bigint) / 86400.0))::int BETWEEN 0 AND 30 THEN '0_30'
      WHEN FLOOR(((due_date - $1::bigint) / 86400.0))::int BETWEEN 31 AND 60 THEN '31_60'
      WHEN FLOOR(((due_date - $1::bigint) / 86400.0))::int BETWEEN 61 AND 90 THEN '61_90'
      ELSE '90_plus'
    END AS bucket,
    funded_amount_num
  FROM active
)
SELECT bucket, COUNT(*)::int, COALESCE(SUM(funded_amount_num),0)::text
FROM classified
GROUP BY bucket
`
	rows, err := q.Query(ctx, query, asOf)
	if err != nil {
		return nil, fmt.Errorf("queries: get pool maturity ladder: %w", err)
	}
	defer rows.Close()
	by := map[string]struct {
		count int
		fund  string
	}{}
	for rows.Next() {
		var b string
		var c int
		var f string
		if err := rows.Scan(&b, &c, &f); err != nil {
			return nil, fmt.Errorf("queries: scan maturity bucket: %w", err)
		}
		by[b] = struct {
			count int
			fund  string
		}{count: c, fund: f}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate maturity buckets: %w", err)
	}

	const totalsQuery = `
SELECT COALESCE(SUM(funded_amount::numeric),0)::text, COUNT(*)::int
FROM invoices
WHERE status IN ('Funded', 'Active', 'Confirmed')`
	var totalFund string
	var totalCount int
	if err := q.QueryRow(ctx, totalsQuery).Scan(&totalFund, &totalCount); err != nil {
		return nil, fmt.Errorf("queries: get maturity totals: %w", err)
	}

	min0, max30, min31, max60, min61, max90, min91 := 0, 30, 31, 60, 61, 90, 91
	defs := []struct {
		key   string
		label string
		min   *int
		max   *int
	}{
		{key: "overdue", label: "Overdue", min: nil, max: nil},
		{key: "0_30", label: "Due in 0-30 days", min: &min0, max: &max30},
		{key: "31_60", label: "Due in 31-60 days", min: &min31, max: &max60},
		{key: "61_90", label: "Due in 61-90 days", min: &min61, max: &max90},
		{key: "90_plus", label: "Due in 90+ days", min: &min91, max: nil},
	}
	resp := &MaturityLadderResponse{
		AsOfUnix:                   asOf,
		Timezone:                   "UTC",
		StatusFilter:               []string{"Funded", "Active", "Confirmed"},
		TotalActiveFundedPrincipal: totalFund,
		TotalInvoiceCount:          totalCount,
		Buckets:                    make([]MaturityBucket, 0, len(defs)),
	}
	for _, d := range defs {
		v := by[d.key]
		fund := v.fund
		if fund == "" {
			fund = "0"
		}
		resp.Buckets = append(resp.Buckets, MaturityBucket{
			Label: d.label, MinDaysFromNow: d.min, MaxDaysFromNow: d.max,
			InvoiceCount: v.count, OutstandingFund: fund,
		})
	}
	return resp, nil
}

type LPCashFlowEvent struct {
	ID             int64  `json:"id"`
	EventID        string `json:"event_id"`
	EventType      string `json:"event_type"`
	Amount         string `json:"amount,omitempty"`
	Shares         string `json:"shares,omitempty"`
	YieldAmount    string `json:"yield_amount,omitempty"`
	Ledger         int32  `json:"ledger"`
	LedgerClosedAt int64  `json:"ledger_closed_at"`
	TransactionRef string `json:"transaction_ref"`
	Asset          string `json:"asset,omitempty"`
	ContractID     string `json:"contract_id"`
}

type LPCashFlowCursor struct {
	LedgerClosedAt int64
	ID             int64
}

func EncodeLPCashFlowCursor(c LPCashFlowCursor) string {
	raw := strconv.FormatInt(c.LedgerClosedAt, 10) + ":" + strconv.FormatInt(c.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func DecodeLPCashFlowCursor(s string) (LPCashFlowCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return LPCashFlowCursor{}, fmt.Errorf("%w: not valid base64url", ErrInvalidCursor)
	}
	tsStr, idStr, ok := strings.Cut(string(decoded), ":")
	if !ok {
		return LPCashFlowCursor{}, fmt.Errorf("%w: missing id", ErrInvalidCursor)
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return LPCashFlowCursor{}, fmt.Errorf("%w: bad timestamp", ErrInvalidCursor)
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id < 0 {
		return LPCashFlowCursor{}, fmt.Errorf("%w: bad id", ErrInvalidCursor)
	}
	return LPCashFlowCursor{LedgerClosedAt: ts, ID: id}, nil
}

type LPCashFlowResponse struct {
	Address    string            `json:"address"`
	Data       []LPCashFlowEvent `json:"data"`
	Limit      int               `json:"limit"`
	NextCursor *string           `json:"next_cursor"`
}

// GetLPCashFlow returns paginated deposit/withdraw/yield events for an LP.
// transaction_ref is the indexed event_id (stable unique id); ledger is also returned.
func GetLPCashFlow(ctx context.Context, q Querier, address string, after *LPCashFlowCursor, limit int) (*LPCashFlowResponse, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	args := []any{address}
	predicates := []string{"e.data ->> 'account' = $1", "e.event_type IN ('lp_deposited','lp_withdrawn','repayment_received','yield_distribution')"}
	if after != nil {
		args = append(args, after.LedgerClosedAt, after.ID)
		predicates = append(predicates, fmt.Sprintf("(e.ledger_closed_at, e.id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	query := fmt.Sprintf(`
SELECT e.id, e.event_id, e.event_type,
       COALESCE(e.data ->> 'amount', '') AS amount,
       COALESCE(e.data ->> 'shares', '') AS shares,
       COALESCE(e.data ->> 'yield_amount', '') AS yield_amount,
       e.ledger, e.ledger_closed_at, e.contract_id,
       COALESCE(e.data ->> 'asset', '') AS asset
FROM events_log e
WHERE %s
ORDER BY e.ledger_closed_at DESC, e.id DESC
LIMIT $%d
`, strings.Join(predicates, " AND "), len(args))

	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("queries: get lp cash flow: %w", err)
	}
	defer rows.Close()

	items := make([]LPCashFlowEvent, 0, limit+1)
	for rows.Next() {
		var it LPCashFlowEvent
		if err := rows.Scan(&it.ID, &it.EventID, &it.EventType, &it.Amount, &it.Shares, &it.YieldAmount, &it.Ledger, &it.LedgerClosedAt, &it.ContractID, &it.Asset); err != nil {
			return nil, fmt.Errorf("queries: scan lp cash flow: %w", err)
		}
		it.TransactionRef = it.EventID
		if it.Amount == "" {
			it.Amount = "0"
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("queries: iterate lp cash flow: %w", err)
	}

	var next *string
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		c := EncodeLPCashFlowCursor(LPCashFlowCursor{LedgerClosedAt: last.LedgerClosedAt, ID: last.ID})
		next = &c
	}
	return &LPCashFlowResponse{Address: address, Data: items, Limit: limit, NextCursor: next}, nil
}
