package db

import (
	"context"
	"encoding/json"
	"testing"
)

func insertAnalyticsInvoice(t *testing.T, ctx context.Context, id, issuer, buyer, status string, face, funded int64, dueDate, createdAt int64) {
	t.Helper()
	_, err := Pool.Exec(ctx, `
		INSERT INTO invoices (id, issuer, buyer, face_value, discount_bps, funded_amount, due_date, status, created_at)
		VALUES ($1,$2,$3,$4,0,$5,$6,$7,$8)
		ON CONFLICT (id) DO NOTHING
	`, id, issuer, buyer, face, funded, dueDate, status, createdAt)
	if err != nil {
		t.Fatalf("insert invoice %s: %v", id, err)
	}
	t.Cleanup(func() {
		_, _ = Pool.Exec(context.Background(), `DELETE FROM invoices WHERE id = $1`, id)
	})
}

func TestGetIssuerReceivablesAging(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	issuer := "GISSUERAGINGTEST123456789012345678901234567890123456"
	other := "GOTHERAGINGTEST1234567890123456789012345678901234567"
	now := int64(1_700_000_000)
	day := int64(86400)

	insertAnalyticsInvoice(t, ctx, "aging-notdue", issuer, other, "Funded", 1000, 800, now+5*day, now-10*day)
	insertAnalyticsInvoice(t, ctx, "aging-10", issuer, other, "Active", 500, 400, now-10*day, now-20*day)
	insertAnalyticsInvoice(t, ctx, "aging-45", issuer, other, "Confirmed", 200, 150, now-45*day, now-60*day)
	insertAnalyticsInvoice(t, ctx, "aging-70", issuer, other, "Funded", 300, 250, now-70*day, now-90*day)
	insertAnalyticsInvoice(t, ctx, "aging-120", issuer, other, "Funded", 100, 90, now-120*day, now-130*day)
	// excluded statuses
	insertAnalyticsInvoice(t, ctx, "aging-repaid", issuer, other, "Repaid", 999, 999, now-10*day, now-20*day)
	insertAnalyticsInvoice(t, ctx, "aging-defaulted", issuer, other, "Defaulted", 999, 999, now-10*day, now-20*day)
	// different issuer
	insertAnalyticsInvoice(t, ctx, "aging-other", other, issuer, "Funded", 777, 777, now-10*day, now-20*day)

	got, err := GetIssuerReceivablesAging(ctx, Pool, issuer, now)
	if err != nil {
		t.Fatalf("GetIssuerReceivablesAging: %v", err)
	}
	if got.Issuer != issuer || got.Timezone != "UTC" {
		t.Fatalf("meta: %+v", got)
	}
	if got.TotalInvoiceCount != 5 {
		t.Fatalf("total count=%d want 5", got.TotalInvoiceCount)
	}
	if got.TotalOutstandingFaceValue != "2100" {
		t.Fatalf("total face=%s", got.TotalOutstandingFaceValue)
	}
	if got.TotalOutstandingFunded != "1690" {
		t.Fatalf("total funded=%s", got.TotalOutstandingFunded)
	}
	if len(got.Buckets) != 5 {
		t.Fatalf("buckets=%d", len(got.Buckets))
	}
	// buckets: not_due, 0_30, 31_60, 61_90, 90_plus
	assertBucket := func(i, count int, face, fund string) {
		t.Helper()
		b := got.Buckets[i]
		if b.InvoiceCount != count || b.OutstandingFace != face || b.OutstandingFund != fund {
			t.Fatalf("bucket %d (%s): got count=%d face=%s fund=%s", i, b.Label, b.InvoiceCount, b.OutstandingFace, b.OutstandingFund)
		}
	}
	assertBucket(0, 1, "1000", "800") // not due
	assertBucket(1, 1, "500", "400")  // 0-30
	assertBucket(2, 1, "200", "150")  // 31-60
	assertBucket(3, 1, "300", "250")  // 61-90
	assertBucket(4, 1, "100", "90")   // 90+

	// boundary: exactly 30 days past due falls into 0-30
	insertAnalyticsInvoice(t, ctx, "aging-30-boundary", issuer, other, "Funded", 10, 5, now-30*day, now-40*day)
	got2, err := GetIssuerReceivablesAging(ctx, Pool, issuer, now)
	if err != nil {
		t.Fatalf("GetIssuerReceivablesAging boundary: %v", err)
	}
	if got2.Buckets[1].InvoiceCount != 2 {
		t.Fatalf("30-day boundary bucket count=%d", got2.Buckets[1].InvoiceCount)
	}

	// empty issuer
	empty, err := GetIssuerReceivablesAging(ctx, Pool, "GEMPTYNOINVOICESXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX", now)
	if err != nil {
		t.Fatalf("empty: %v", err)
	}
	if empty.TotalInvoiceCount != 0 || empty.TotalOutstandingFunded != "0" || len(empty.Buckets) != 5 {
		t.Fatalf("empty unexpected: %+v", empty)
	}
}

func TestGetPoolExposureByBuyer(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	issuer := "GISSUEREXPOSURE12345678901234567890123456789012345"
	buyerA := "GBUYERAEXPOSURE1234567890123456789012345678901234"
	buyerB := "GBUYERBEXPOSURE1234567890123456789012345678901234"
	now := int64(1_700_000_000)

	insertAnalyticsInvoice(t, ctx, "exp-a1", issuer, buyerA, "Funded", 1000, 600, now+1000, now)
	insertAnalyticsInvoice(t, ctx, "exp-a2", issuer, buyerA, "Active", 1000, 400, now+1000, now)
	insertAnalyticsInvoice(t, ctx, "exp-b1", issuer, buyerB, "Confirmed", 500, 250, now+1000, now)
	// excluded
	insertAnalyticsInvoice(t, ctx, "exp-repaid", issuer, buyerB, "Repaid", 999, 999, now+1000, now)
	insertAnalyticsInvoice(t, ctx, "exp-default", issuer, buyerB, "Defaulted", 999, 999, now+1000, now)
	insertAnalyticsInvoice(t, ctx, "exp-created", issuer, buyerB, "Created", 999, 999, now+1000, now)

	got, err := GetPoolExposureByBuyer(ctx, Pool, now)
	if err != nil {
		t.Fatalf("GetPoolExposureByBuyer: %v", err)
	}
	if got.TotalFundedPrincipal != "1250" || got.TotalInvoiceCount != 3 {
		t.Fatalf("totals: %+v", got)
	}
	if len(got.Buyers) != 2 {
		t.Fatalf("buyers len=%d: %+v", len(got.Buyers), got.Buyers)
	}
	// ordered by funded desc: buyerA 1000, buyerB 250
	if got.Buyers[0].Buyer != buyerA || got.Buyers[0].ActiveFundedPrincipal != "1000" || got.Buyers[0].InvoiceCount != 2 {
		t.Fatalf("buyerA: %+v", got.Buyers[0])
	}
	if got.Buyers[1].Buyer != buyerB || got.Buyers[1].ActiveFundedPrincipal != "250" || got.Buyers[1].InvoiceCount != 1 {
		t.Fatalf("buyerB: %+v", got.Buyers[1])
	}
	if got.Buyers[0].ShareBps+got.Buyers[1].ShareBps != 10000 {
		t.Fatalf("shares not reconciled: %d + %d", got.Buyers[0].ShareBps, got.Buyers[1].ShareBps)
	}
}

func TestGetPoolMaturityLadder(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	issuer := "GISSUERMATURITY1234567890123456789012345678901234"
	buyer := "GBUYERMATURITY12345678901234567890123456789012345"
	now := int64(1_700_000_000)
	day := int64(86400)

	insertAnalyticsInvoice(t, ctx, "mat-overdue", issuer, buyer, "Funded", 100, 70, now-1, now)
	insertAnalyticsInvoice(t, ctx, "mat-0-30", issuer, buyer, "Active", 100, 50, now+10*day, now)
	insertAnalyticsInvoice(t, ctx, "mat-31-60", issuer, buyer, "Confirmed", 100, 30, now+45*day, now)
	insertAnalyticsInvoice(t, ctx, "mat-61-90", issuer, buyer, "Funded", 100, 20, now+75*day, now)
	insertAnalyticsInvoice(t, ctx, "mat-90plus", issuer, buyer, "Funded", 100, 10, now+120*day, now)
	// excluded
	insertAnalyticsInvoice(t, ctx, "mat-repaid", issuer, buyer, "Repaid", 100, 999, now+10*day, now)

	got, err := GetPoolMaturityLadder(ctx, Pool, now)
	if err != nil {
		t.Fatalf("GetPoolMaturityLadder: %v", err)
	}
	if got.TotalInvoiceCount != 5 || got.TotalActiveFundedPrincipal != "180" {
		t.Fatalf("totals: %+v", got)
	}
	if len(got.Buckets) != 5 {
		t.Fatalf("buckets len=%d", len(got.Buckets))
	}
	wantFunds := []string{"70", "50", "30", "20", "10"}
	for i, w := range wantFunds {
		if got.Buckets[i].OutstandingFund != w || got.Buckets[i].InvoiceCount != 1 {
			t.Fatalf("bucket %d: %+v", i, got.Buckets[i])
		}
	}
	if got.Buckets[0].Label != "Overdue" {
		t.Fatalf("first bucket: %+v", got.Buckets[0])
	}

	sum := 0
	for _, b := range got.Buckets {
		sum += b.InvoiceCount
	}
	if sum != got.TotalInvoiceCount {
		t.Fatalf("bucket counts do not reconcile: %d != %d", sum, got.TotalInvoiceCount)
	}
}

func TestGetLPCashFlow(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	addr := "GLPCASHFLOWTEST1234567890123456789012345678901234"
	other := "GOTHERLPTEST1234567890123456789012345678901234567"
	now := int64(1_700_000_000)

	insertEvent := func(id string, eventType string, account string, ledger int32, closedAt int64, amount, shares, yield string) {
		t.Helper()
		payload := map[string]any{"account": account, "amount": amount, "shares": shares, "yield_amount": yield}
		b, _ := json.Marshal(payload)
		_, err := Pool.Exec(ctx, `
			INSERT INTO events_log (event_id, contract_id, ledger, ledger_closed_at, event_type, data)
			VALUES ($1, 'CCONTRACT', $2, $3, $4, $5::jsonb)
			ON CONFLICT (event_id) DO NOTHING
		`, id, ledger, closedAt, eventType, string(b))
		if err != nil {
			t.Fatalf("insert event %s: %v", id, err)
		}
		t.Cleanup(func() { _, _ = Pool.Exec(context.Background(), `DELETE FROM events_log WHERE event_id=$1`, id) })
	}

	insertEvent("cf-1", "lp_deposited", addr, 100, now-300, "1000", "990", "")
	insertEvent("cf-2", "lp_withdrawn", addr, 101, now-200, "200", "198", "")
	insertEvent("cf-3", "yield_distribution", addr, 102, now-100, "50", "", "10")
	// other account / irrelevant event
	insertEvent("cf-other", "lp_deposited", other, 103, now-50, "999", "999", "")
	insertEvent("cf-irrelevant", "invoice_created", addr, 104, now-10, "1", "", "")

	page1, err := GetLPCashFlow(ctx, Pool, addr, nil, 2)
	if err != nil {
		t.Fatalf("GetLPCashFlow page1: %v", err)
	}
	if page1.Address != addr || len(page1.Data) != 2 || page1.NextCursor == nil {
		t.Fatalf("page1: %+v", page1)
	}
	if page1.Data[0].EventType != "yield_distribution" || page1.Data[0].TransactionRef == "" {
		t.Fatalf("page1[0]: %+v", page1.Data[0])
	}
	if page1.Data[0].Ledger != 102 || page1.Data[0].LedgerClosedAt != now-100 {
		t.Fatalf("page1 ledger fields: %+v", page1.Data[0])
	}
	if page1.Data[1].EventType != "lp_withdrawn" {
		t.Fatalf("page1[1]: %+v", page1.Data[1])
	}

	cur, err := DecodeLPCashFlowCursor(*page1.NextCursor)
	if err != nil {
		t.Fatalf("decode cursor: %v", err)
	}
	page2, err := GetLPCashFlow(ctx, Pool, addr, &cur, 2)
	if err != nil {
		t.Fatalf("GetLPCashFlow page2: %v", err)
	}
	if len(page2.Data) != 1 || page2.Data[0].EventType != "lp_deposited" || page2.NextCursor != nil {
		t.Fatalf("page2: %+v", page2)
	}

	// invalid cursor
	_, err = DecodeLPCashFlowCursor("!!!")
	if err == nil {
		t.Fatalf("expected invalid cursor error")
	}

	// empty
	empty, err := GetLPCashFlow(ctx, Pool, "GNOEVENTS1234567890123456789012345678901234567890", nil, 20)
	if err != nil {
		t.Fatalf("empty: %v", err)
	}
	if len(empty.Data) != 0 || empty.NextCursor != nil {
		t.Fatalf("empty: %+v", empty)
	}
}

func TestLPCashFlowCursorRoundTrip(t *testing.T) {
	c := LPCashFlowCursor{LedgerClosedAt: 123, ID: 456}
	got, err := DecodeLPCashFlowCursor(EncodeLPCashFlowCursor(c))
	if err != nil {
		t.Fatal(err)
	}
	if got != c {
		t.Fatalf("got %+v want %+v", got, c)
	}
	_, err = DecodeLPCashFlowCursor("bad")
	if err == nil {
		t.Fatal("expected error")
	}
}
