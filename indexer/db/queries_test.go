package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInvoiceUpdatesEnforceLifecycle(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()

	tests := []struct {
		name      string
		target    string
		validFrom []string
		staleFrom string
		update    func(context.Context, Querier, string) error
	}{
		{
			name:      "listed",
			target:    "Listed",
			validFrom: []string{"Created"},
			staleFrom: "Funded",
			update: func(ctx context.Context, q Querier, id string) error {
				return UpdateInvoiceListed(ctx, q, id, "Listed", 250)
			},
		},
		{
			name:      "funded",
			target:    "Funded",
			validFrom: []string{"Listed"},
			staleFrom: "Active",
			update: func(ctx context.Context, q Querier, id string) error {
				return UpdateInvoiceFunded(ctx, q, id, "Funded", "100", 1)
			},
		},
		{
			name:      "active",
			target:    "Active",
			validFrom: []string{"Funded"},
			staleFrom: "Confirmed",
			update: func(ctx context.Context, q Querier, id string) error {
				return UpdateInvoiceShipped(ctx, q, id, "Active", 1)
			},
		},
		{
			name:      "confirmed",
			target:    "Confirmed",
			validFrom: []string{"Active"},
			staleFrom: "Repaid",
			update: func(ctx context.Context, q Querier, id string) error {
				return UpdateInvoiceDeliveryConfirmed(ctx, q, id, "Confirmed", 1)
			},
		},
		{
			name:      "repaid",
			target:    "Repaid",
			validFrom: []string{"Confirmed"},
			staleFrom: "Repaid",
			update: func(ctx context.Context, q Querier, id string) error {
				return UpdateInvoiceRepaid(ctx, q, id, "Repaid", 1)
			},
		},
		{
			name:      "defaulted",
			target:    "Defaulted",
			validFrom: []string{"Funded", "Active", "Confirmed"},
			staleFrom: "Defaulted",
			update: func(ctx context.Context, q Querier, id string) error {
				return UpdateInvoiceStatus(ctx, q, id, "Defaulted")
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name+"/not-found", func(t *testing.T) {
			err := test.update(ctx, Pool, newTestInvoiceID())
			if !errors.Is(err, ErrInvoiceNotFound) {
				t.Fatalf("expected ErrInvoiceNotFound, got %v", err)
			}
		})

		t.Run(test.name+"/stale", func(t *testing.T) {
			id := insertTestInvoice(t, ctx, test.staleFrom)
			err := test.update(ctx, Pool, id)
			if !errors.Is(err, ErrInvalidInvoiceTransition) {
				t.Fatalf("expected ErrInvalidInvoiceTransition, got %v", err)
			}
			assertInvoiceStatus(t, ctx, id, test.staleFrom)
		})

		for _, source := range test.validFrom {
			t.Run(test.name+"/from-"+source, func(t *testing.T) {
				id := insertTestInvoice(t, ctx, source)
				if err := test.update(ctx, Pool, id); err != nil {
					t.Fatalf("update invoice: %v", err)
				}
				assertInvoiceStatus(t, ctx, id, test.target)
			})
		}
	}

	t.Run("attestation/not-found", func(t *testing.T) {
		err := UpdateInvoiceAttestation(ctx, Pool, newTestInvoiceID(), "agent", "", 0, 1)
		if !errors.Is(err, ErrInvoiceNotFound) {
			t.Fatalf("expected ErrInvoiceNotFound, got %v", err)
		}
	})
}

func TestPlatformHistoryQueries(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	party := "GPARTYHISTORYTEST"
	other := "GOTHERPARTYTEST"
	now := int64(2_000_000_000)

	type invoiceState struct {
		status   string
		dueDate  int64
		repaidAt *int64
		asBuyer  bool
	}
	day := int64(86400)
	repaidOneDayLate := now - 9*day
	repaidThreeDaysLate := now - 7*day
	states := []invoiceState{
		{status: "Repaid", dueDate: now - 10*day, repaidAt: &repaidOneDayLate},
		{status: "Repaid", dueDate: now - 10*day, repaidAt: &repaidThreeDaysLate, asBuyer: true},
		{status: "Defaulted", dueDate: now - day},
		{status: "Confirmed", dueDate: now - day, asBuyer: true},
		{status: "Created", dueDate: now + day},
	}

	ids := make([]string, 0, len(states))
	for _, state := range states {
		id := newTestInvoiceID()
		issuer, buyer := party, other
		if state.asBuyer {
			issuer, buyer = other, party
		}
		if _, err := Pool.Exec(ctx, `
			INSERT INTO invoices (
				id, issuer, buyer, face_value, discount_bps, due_date,
				status, created_at, repaid_at
			) VALUES ($1, $2, $3, '100', 0, $4, $5, $6, $7)
		`, id, issuer, buyer, state.dueDate, state.status, now-20*day, state.repaidAt); err != nil {
			t.Fatalf("insert invoice: %v", err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		_, _ = Pool.Exec(context.Background(), `DELETE FROM invoice_document_hashes WHERE invoice_id = ANY($1)`, ids)
		_, _ = Pool.Exec(context.Background(), `DELETE FROM invoices WHERE id = ANY($1)`, ids)
	})

	history, err := GetPartyHistory(ctx, Pool, party, now)
	if err != nil {
		t.Fatalf("GetPartyHistory: %v", err)
	}
	if history.TotalInvoices != 5 || history.RepaidInvoices != 2 || history.DefaultedInvoices != 1 || history.LateInvoices != 1 {
		t.Fatalf("history counts = %#v", history)
	}
	if history.AverageDaysLate == nil || *history.AverageDaysLate != 2 {
		t.Fatalf("averageDaysLate = %v", history.AverageDaysLate)
	}

	empty, err := GetPartyHistory(ctx, Pool, "GNOBODY", now)
	if err != nil {
		t.Fatalf("GetPartyHistory empty: %v", err)
	}
	if empty.TotalInvoices != 0 || empty.AverageDaysLate != nil {
		t.Fatalf("empty history = %#v", empty)
	}

	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := StoreInvoiceDocumentHash(ctx, Pool, ids[0], hash); err != nil {
		t.Fatalf("store first hash: %v", err)
	}
	if err := StoreInvoiceDocumentHash(ctx, Pool, ids[1], hash); err != nil {
		t.Fatalf("store duplicate hash: %v", err)
	}
	matches, err := GetInvoiceIDsByDocumentHash(ctx, Pool, hash)
	if err != nil {
		t.Fatalf("GetInvoiceIDsByDocumentHash: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("matches = %#v", matches)
	}
	missing, err := GetInvoiceIDsByDocumentHash(ctx, Pool, "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789")
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing = %#v, err = %v", missing, err)
	}
}

func insertTestInvoice(t *testing.T, ctx context.Context, status string) string {
	t.Helper()
	id := newTestInvoiceID()
	_, err := Pool.Exec(ctx, `
		INSERT INTO invoices (id, issuer, buyer, face_value, discount_bps, due_date, status, created_at)
		VALUES ($1, 'issuer', 'buyer', 100, 0, 0, $2, 0)
	`, id, status)
	if err != nil {
		t.Fatalf("insert test invoice: %v", err)
	}
	t.Cleanup(func() {
		if _, err := Pool.Exec(context.Background(), `DELETE FROM invoices WHERE id = $1`, id); err != nil {
			t.Errorf("delete test invoice: %v", err)
		}
	})
	return id
}

func assertInvoiceStatus(t *testing.T, ctx context.Context, id, want string) {
	t.Helper()
	var got string
	if err := Pool.QueryRow(ctx, `SELECT status FROM invoices WHERE id = $1`, id).Scan(&got); err != nil {
		t.Fatalf("read invoice status: %v", err)
	}
	if got != want {
		t.Fatalf("invoice status = %q, want %q", got, want)
	}
}

func newTestInvoiceID() string {
	return fmt.Sprintf("queries-test-%d", time.Now().UnixNano())
}

// skipIfNoDB skips the test when TEST_DATABASE_URL is not set.
// This allows go test ./... to pass in CI without a live database.
func skipIfNoDB(t *testing.T) {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL not set â€” skipping DB integration test")
	}
}

func TestMain(m *testing.M) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL != "" {
		ctx := context.Background()
		if err := InitDB(ctx, dbURL); err != nil {
			fmt.Fprintf(os.Stderr, "failed to init test DB: %v\n", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func TestInsertAndGetInvoice(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("testid%d", time.Now().UnixNano())
	inv := &DbInvoice{
		ID:           id,
		Issuer:       "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
		Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
		FaceValue:    "1000000000",
		DiscountBps:  0,
		FundedAmount: "0",
		DueDate:      time.Now().Add(30 * 24 * time.Hour).Unix(),
		Status:       "Created",
		CreatedAt:    time.Now().Unix(),
	}

	if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil {
		t.Fatalf("GetInvoiceByID: %v", err)
	}
	if got == nil {
		t.Fatal("GetInvoiceByID: returned nil, want invoice")
	}
	if got.ID != id {
		t.Errorf("GetInvoiceByID: got ID %q, want %q", got.ID, id)
	}
	if got.Issuer != inv.Issuer {
		t.Errorf("GetInvoiceByID: got Issuer %q, want %q", got.Issuer, inv.Issuer)
	}
	if got.FaceValue != inv.FaceValue {
		t.Errorf("GetInvoiceByID: got FaceValue %q, want %q", got.FaceValue, inv.FaceValue)
	}
}

func TestInsertInvoiceDuplicateIsIgnored(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("duplicate-test%d", time.Now().UnixNano())
	inv := newTestInvoice(id)

	inserted, err := InsertInvoice(ctx, Pool, inv)
	if err != nil {
		t.Fatalf("first InsertInvoice: %v", err)
	}
	if !inserted {
		t.Fatal("first InsertInvoice: got inserted=false, want true")
	}

	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	inserted, err = InsertInvoice(ctx, Pool, inv)
	if err != nil {
		t.Fatalf("duplicate InsertInvoice: %v", err)
	}
	if inserted {
		t.Fatal("duplicate InsertInvoice: got inserted=true, want false")
	}

	var count int
	if err := Pool.QueryRow(ctx, "SELECT COUNT(*) FROM invoices WHERE id = $1", id).Scan(&count); err != nil {
		t.Fatalf("count inserted invoices: %v", err)
	}
	if count != 1 {
		t.Errorf("invoice row count: got %d, want 1", count)
	}
}

func TestGetInvoiceByID_NotFound(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	got, err := GetInvoiceByID(ctx, Pool, "nonexistent-id-xyz")
	if err != nil {
		t.Fatalf("GetInvoiceByID not found: unexpected error: %v", err)
	}
	if got != nil {
		t.Errorf("GetInvoiceByID not found: want nil, got %+v", got)
	}
}

func TestGetInvoicesPage(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id1 := fmt.Sprintf("page-test-a%d", time.Now().UnixNano())
	id2 := fmt.Sprintf("page-test-b%d", time.Now().UnixNano())

	issuer := "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
	for _, id := range []string{id1, id2} {
		inv := &DbInvoice{
			ID:           id,
			Issuer:       issuer,
			Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
			FaceValue:    "500000000",
			DiscountBps:  0,
			FundedAmount: "0",
			DueDate:      time.Now().Add(30 * 24 * time.Hour).Unix(),
			Status:       "Created",
			CreatedAt:    time.Now().Unix(),
		}
		if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
			t.Fatalf("InsertInvoice %s: %v", id, err)
		}
	}
	t.Cleanup(func() {
		if Pool != nil {
			for _, id := range []string{id1, id2} {
				_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
			}
		}
	})

	// Fetch by issuer with limit 10
	invoices, total, err := GetInvoicesPage(ctx, "", issuer, 10, 0)
	if err != nil {
		t.Fatalf("GetInvoicesPage: %v", err)
	}
	if total < 2 {
		t.Errorf("GetInvoicesPage total: got %d, want >= 2", total)
	}
	if len(invoices) < 2 {
		t.Errorf("GetInvoicesPage len: got %d, want >= 2", len(invoices))
	}

	// Fetch with status filter that matches none of our test records
	invoices2, total2, err := GetInvoicesPage(ctx, "Repaid", issuer, 10, 0)
	if err != nil {
		t.Fatalf("GetInvoicesPage status filter: %v", err)
	}
	for _, inv := range invoices2 {
		if inv.Issuer != issuer {
			t.Errorf("status filter returned wrong issuer: %q", inv.Issuer)
		}
		if inv.Status != "Repaid" {
			t.Errorf("status filter returned wrong status: %q", inv.Status)
		}
	}
	_ = total2
}

func TestGetPoolStats_Empty(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	stats, err := GetPoolStats(ctx)
	if err != nil {
		t.Fatalf("GetPoolStats: %v", err)
	}
	// An empty pool_snapshots table returns nil (no error)
	_ = stats
}

func TestGetProtocolStats_Empty(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	stats, err := GetProtocolStats(ctx)
	if err != nil {
		t.Fatalf("GetProtocolStats: %v", err)
	}
	if stats == nil {
		t.Fatal("GetProtocolStats: returned nil, want stats struct")
	}
	// With a fresh test DB, totals should be zero
	if stats.TotalInvoices < 0 {
		t.Errorf("GetProtocolStats TotalInvoices: %d", stats.TotalInvoices)
	}
}

// TestGetProtocolStats_CountsListenerStatuses seeds invoices using the exact
// CapCase statuses the listener writes and asserts every filtered aggregate
// picks them up. It runs inside a transaction that first clears the invoices
// table and is always rolled back, so the expected values are exact and no
// other test's data is affected.
func TestGetProtocolStats_CountsListenerStatuses(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	tx, err := Pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	// `go test ./...` runs packages in parallel against the same database, and
	// other packages (e.g. listener) insert invoices while this test runs. Take
	// an exclusive table lock before clearing so those writers block until this
	// transaction rolls back; otherwise they can commit rows that skew the
	// aggregate assertions below.
	if _, err := tx.Exec(ctx, "LOCK TABLE invoices IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatalf("lock invoices: %v", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM invoices"); err != nil {
		t.Fatalf("clear invoices: %v", err)
	}

	seed := []struct {
		status      string
		funded      string
		discountBps int
	}{
		{"Created", "0", 0},
		{"Listed", "0", 500},
		{"Funded", "1000", 100},
		{"Active", "2000", 200},
		{"Confirmed", "3000", 300},
		{"Repaid", "4000", 400},
		{"Defaulted", "5000", 900},
	}
	for i, s := range seed {
		inv := newTestInvoice(fmt.Sprintf("stats-test%d-%d", time.Now().UnixNano(), i))
		inv.Status = s.status
		inv.FundedAmount = s.funded
		inv.DiscountBps = s.discountBps
		if _, err := InsertInvoice(ctx, tx, inv); err != nil {
			t.Fatalf("InsertInvoice %s: %v", s.status, err)
		}
	}

	stats, err := getProtocolStats(ctx, tx)
	if err != nil {
		t.Fatalf("getProtocolStats: %v", err)
	}

	if stats.TotalInvoices != 7 {
		t.Errorf("TotalInvoices = %d, want 7", stats.TotalInvoices)
	}
	// Funded + Active + Confirmed + Repaid = 1000 + 2000 + 3000 + 4000.
	if stats.TotalUSDCFinanced != "10000" {
		t.Errorf("TotalUSDCFinanced = %q, want %q", stats.TotalUSDCFinanced, "10000")
	}
	// Funded, Active, Confirmed.
	if stats.ActiveInvoiceCount != 3 {
		t.Errorf("ActiveInvoiceCount = %d, want 3", stats.ActiveInvoiceCount)
	}
	if stats.TotalRepaid != 1 {
		t.Errorf("TotalRepaid = %d, want 1", stats.TotalRepaid)
	}
	if stats.TotalDefaulted != 1 {
		t.Errorf("TotalDefaulted = %d, want 1", stats.TotalDefaulted)
	}
	// avg(100, 200, 300, 400) = 250.
	if stats.AverageYieldBps != 250 {
		t.Errorf("AverageYieldBps = %d, want 250", stats.AverageYieldBps)
	}
}

// TestGetProtocolStats_RegisteredIssuersFromRegistryEvents pins the source of
// registered_issuers (#1085): it must come from issuer_registered registry
// events, not from the set of accounts that happen to have invoices.
func TestGetProtocolStats_RegisteredIssuersFromRegistryEvents(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	tx, err := Pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	// Other packages write invoices and events while `go test ./...` runs in
	// parallel; lock both tables so the counts below only see this test's rows.
	if _, err := tx.Exec(ctx, "LOCK TABLE invoices, events_log IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatalf("lock tables: %v", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM invoices"); err != nil {
		t.Fatalf("clear invoices: %v", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM events_log"); err != nil {
		t.Fatalf("clear events_log: %v", err)
	}

	const (
		registeredIssuer = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
		invoiceIssuer    = "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN"
	)

	// An issuer with activity but no registry registration.
	inv := newTestInvoice(fmt.Sprintf("stats-registry%d", time.Now().UnixNano()))
	inv.Issuer = invoiceIssuer
	if _, err := InsertInvoice(ctx, tx, inv); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}

	// A registered issuer with no invoices. Logging the event twice proves the
	// count is DISTINCT by address rather than by event.
	for i := 0; i < 2; i++ {
		eventID := fmt.Sprintf("registry-test-%d-%d", time.Now().UnixNano(), i)
		if err := LogEvent(ctx, tx, eventID, "CREGISTRYCONTRACT", 900001, time.Now().Unix(), "issuer_registered", map[string]string{"address": registeredIssuer}); err != nil {
			t.Fatalf("LogEvent(%d): %v", i, err)
		}
	}

	stats, err := getProtocolStats(ctx, tx)
	if err != nil {
		t.Fatalf("getProtocolStats: %v", err)
	}

	if stats.RegisteredIssuers != 1 {
		t.Errorf("RegisteredIssuers = %d, want 1 (only issuer_registered events count)", stats.RegisteredIssuers)
	}
}

func TestLocateMigrationDir(t *testing.T) {
	// Save original env value
	originalEnv := os.Getenv("INDEXER_MIGRATIONS_DIR")
	defer func() {
		if originalEnv == "" {
			os.Unsetenv("INDEXER_MIGRATIONS_DIR")
		} else {
			os.Setenv("INDEXER_MIGRATIONS_DIR", originalEnv)
		}
	}()

	// Test 1: INDEXER_MIGRATIONS_DIR env var takes precedence
	tempDir := t.TempDir()
	migrationsDir := filepath.Join(tempDir, "migrations")
	if err := os.Mkdir(migrationsDir, 0755); err != nil {
		t.Fatalf("failed to create temp migrations dir: %v", err)
	}
	os.Setenv("INDEXER_MIGRATIONS_DIR", migrationsDir)

	dir, err := locateMigrationDir()
	if err != nil {
		t.Fatalf("locateMigrationDir with env var: %v", err)
	}
	if dir != migrationsDir {
		t.Errorf("locateMigrationDir with env var: got %q, want %q", dir, migrationsDir)
	}

	// Test 2: Invalid INDEXER_MIGRATIONS_DIR returns error
	os.Setenv("INDEXER_MIGRATIONS_DIR", "/nonexistent/path")
	_, err = locateMigrationDir()
	if err == nil {
		t.Error("locateMigrationDir with invalid env var: expected error, got nil")
	}

	// Test 3: Unset env var falls back to relative paths
	os.Unsetenv("INDEXER_MIGRATIONS_DIR")
	dir, err = locateMigrationDir()
	if err != nil {
		// This is expected if running from a directory without migrations
		// The test passes if the function doesn't panic and returns an error
		t.Logf("locateMigrationDir without env var: %v (expected in some contexts)", err)
	} else {
		// If it succeeds, verify it found a valid directory
		info, err := os.Stat(dir)
		if err != nil {
			t.Errorf("locateMigrationDir returned invalid path %q: %v", dir, err)
		}
		if !info.IsDir() {
			t.Errorf("locateMigrationDir returned non-directory: %q", dir)
		}
	}
}

func newTestInvoice(id string) *DbInvoice {
	return &DbInvoice{
		ID:           id,
		Issuer:       "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
		Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
		FaceValue:    "1000000000",
		DiscountBps:  0,
		FundedAmount: "0",
		DueDate:      time.Now().Add(30 * 24 * time.Hour).Unix(),
		Status:       "Created",
		CreatedAt:    time.Now().Unix(),
	}
}

func TestUpdateInvoiceListed(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("listed-test%d", time.Now().UnixNano())
	if _, err := InsertInvoice(ctx, Pool, newTestInvoice(id)); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	if err := UpdateInvoiceListed(ctx, Pool, id, "Listed", 250); err != nil {
		t.Fatalf("UpdateInvoiceListed: %v", err)
	}

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v, got=%v", err, got)
	}
	if got.Status != "Listed" {
		t.Errorf("Status: got %q, want %q", got.Status, "Listed")
	}
	if got.DiscountBps != 250 {
		t.Errorf("DiscountBps: got %d, want %d", got.DiscountBps, 250)
	}
}

func TestUpdateInvoiceFunded(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("funded-test%d", time.Now().UnixNano())
	invoice := newTestInvoice(id)
	invoice.Status = "Listed"
	if _, err := InsertInvoice(ctx, Pool, invoice); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	fundedAt := time.Now().Unix()
	if err := UpdateInvoiceFunded(ctx, Pool, id, "Funded", "950000000", fundedAt); err != nil {
		t.Fatalf("UpdateInvoiceFunded: %v", err)
	}

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v, got=%v", err, got)
	}
	if got.Status != "Funded" {
		t.Errorf("Status: got %q, want %q", got.Status, "Funded")
	}
	if got.FundedAmount != "950000000" {
		t.Errorf("FundedAmount: got %q, want %q", got.FundedAmount, "950000000")
	}
	if got.FundedAt == nil || *got.FundedAt != fundedAt {
		t.Errorf("FundedAt: got %v, want %d", got.FundedAt, fundedAt)
	}
}

func TestUpdateInvoiceShipped(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("shipped-test%d", time.Now().UnixNano())
	invoice := newTestInvoice(id)
	invoice.Status = "Funded"
	if _, err := InsertInvoice(ctx, Pool, invoice); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	shippedAt := time.Now().Unix()
	if err := UpdateInvoiceShipped(ctx, Pool, id, "Active", shippedAt); err != nil {
		t.Fatalf("UpdateInvoiceShipped: %v", err)
	}

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v, got=%v", err, got)
	}
	if got.Status != "Active" {
		t.Errorf("Status: got %q, want %q", got.Status, "Active")
	}
	if got.ShippedAt == nil || *got.ShippedAt != shippedAt {
		t.Errorf("ShippedAt: got %v, want %d", got.ShippedAt, shippedAt)
	}
	if !got.IssuerConfirmed {
		t.Error("IssuerConfirmed: got false, want true")
	}
}

func TestUpdateInvoiceDeliveryConfirmed(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("delivered-test%d", time.Now().UnixNano())
	invoice := newTestInvoice(id)
	invoice.Status = "Active"
	if _, err := InsertInvoice(ctx, Pool, invoice); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	confirmedAt := time.Now().Unix()
	if err := UpdateInvoiceDeliveryConfirmed(ctx, Pool, id, "Confirmed", confirmedAt); err != nil {
		t.Fatalf("UpdateInvoiceDeliveryConfirmed: %v", err)
	}

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v, got=%v", err, got)
	}
	if got.Status != "Confirmed" {
		t.Errorf("Status: got %q, want %q", got.Status, "Confirmed")
	}
	if !got.BuyerConfirmed {
		t.Error("BuyerConfirmed: got false, want true")
	}
	if got.BuyerConfirmedAt == nil || *got.BuyerConfirmedAt != confirmedAt {
		t.Errorf("BuyerConfirmedAt: got %v, want %d", got.BuyerConfirmedAt, confirmedAt)
	}
}

func TestUpdateInvoiceRepaid(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("repaid-test%d", time.Now().UnixNano())
	invoice := newTestInvoice(id)
	invoice.Status = "Confirmed"
	if _, err := InsertInvoice(ctx, Pool, invoice); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	repaidAt := time.Now().Unix()
	if err := UpdateInvoiceRepaid(ctx, Pool, id, "Repaid", repaidAt); err != nil {
		t.Fatalf("UpdateInvoiceRepaid: %v", err)
	}

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v, got=%v", err, got)
	}
	if got.Status != "Repaid" {
		t.Errorf("Status: got %q, want %q", got.Status, "Repaid")
	}
	if got.RepaidAt == nil || *got.RepaidAt != repaidAt {
		t.Errorf("RepaidAt: got %v, want %d", got.RepaidAt, repaidAt)
	}
}

func TestUpdateInvoiceStatus(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("status-test%d", time.Now().UnixNano())
	invoice := newTestInvoice(id)
	invoice.Status = "Funded"
	if _, err := InsertInvoice(ctx, Pool, invoice); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	if err := UpdateInvoiceStatus(ctx, Pool, id, "Defaulted"); err != nil {
		t.Fatalf("UpdateInvoiceStatus: %v", err)
	}

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v, got=%v", err, got)
	}
	if got.Status != "Defaulted" {
		t.Errorf("Status: got %q, want %q", got.Status, "Defaulted")
	}
}

func TestUpdatePoolStats(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	original, err := GetPoolStats(ctx)
	if err != nil {
		t.Fatalf("GetPoolStats (baseline): %v", err)
	}
	t.Cleanup(func() {
		if Pool == nil || original == nil {
			return
		}
		_ = UpdatePoolStats(ctx, original)
	})

	newStats := &DbPoolStats{
		TotalDeposits:         "5000000000",
		TotalFunded:           "3000000000",
		AvailableLiquidity:    "2000000000",
		UtilizationRateBps:    6000,
		TotalYieldDistributed: "15000000",
		ActiveInvoiceCount:    4,
		TotalShares:           "5000000000",
	}
	if err := UpdatePoolStats(ctx, newStats); err != nil {
		t.Fatalf("UpdatePoolStats: %v", err)
	}

	got, err := GetPoolStats(ctx)
	if err != nil {
		t.Fatalf("GetPoolStats: %v", err)
	}
	if got == nil {
		t.Fatal("GetPoolStats: returned nil after update")
	}
	if got.TotalDeposits != newStats.TotalDeposits {
		t.Errorf("TotalDeposits: got %q, want %q", got.TotalDeposits, newStats.TotalDeposits)
	}
	if got.UtilizationRateBps != newStats.UtilizationRateBps {
		t.Errorf("UtilizationRateBps: got %d, want %d", got.UtilizationRateBps, newStats.UtilizationRateBps)
	}
	if got.ActiveInvoiceCount != newStats.ActiveInvoiceCount {
		t.Errorf("ActiveInvoiceCount: got %d, want %d", got.ActiveInvoiceCount, newStats.ActiveInvoiceCount)
	}
}

func TestLogEventAndProcessedLookups(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	eventID := fmt.Sprintf("event-test-%d", time.Now().UnixNano())
	contractID := "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C"
	ledger := int32(123456)
	payload := map[string]string{"kind": "test"}

	if err := LogEvent(ctx, Pool, eventID, contractID, ledger, time.Now().Unix(), "invoice_listed", payload); err != nil {
		t.Fatalf("LogEvent: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM events_log WHERE event_id = $1", eventID)
		}
	})

	// LogEvent must be idempotent on conflict (ON CONFLICT DO NOTHING).
	if err := LogEvent(ctx, Pool, eventID, contractID, ledger, time.Now().Unix(), "invoice_listed", payload); err != nil {
		t.Fatalf("LogEvent (duplicate): %v", err)
	}

	processed, err := IsEventProcessed(ctx, eventID)
	if err != nil {
		t.Fatalf("IsEventProcessed: %v", err)
	}
	if !processed {
		t.Error("IsEventProcessed: got false, want true")
	}

	unknownProcessed, err := IsEventProcessed(ctx, "does-not-exist-"+eventID)
	if err != nil {
		t.Fatalf("IsEventProcessed (unknown): %v", err)
	}
	if unknownProcessed {
		t.Error("IsEventProcessed (unknown): got true, want false")
	}

	statuses, err := AreEventsProcessed(ctx, []string{eventID, "does-not-exist-" + eventID})
	if err != nil {
		t.Fatalf("AreEventsProcessed: %v", err)
	}
	if !statuses[eventID] {
		t.Errorf("AreEventsProcessed: expected %q to be processed", eventID)
	}

	empty, err := AreEventsProcessed(ctx, nil)
	if err != nil {
		t.Fatalf("AreEventsProcessed (empty ids): %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("AreEventsProcessed (empty ids): got %d entries, want 0", len(empty))
	}

	events, err := GetRecentEvents(ctx, 10, "")
	if err != nil {
		t.Fatalf("GetRecentEvents: %v", err)
	}
	found := false
	for _, ev := range events {
		if ev.EventID == eventID {
			found = true
			if ev.ContractID != contractID {
				t.Errorf("GetRecentEvents: got ContractID %q, want %q", ev.ContractID, contractID)
			}
		}
	}
	if !found {
		t.Errorf("GetRecentEvents: expected event %q in results", eventID)
	}

	latest, err := GetLatestProcessedLedger(ctx)
	if err != nil {
		t.Fatalf("GetLatestProcessedLedger: %v", err)
	}
	if latest < ledger {
		t.Errorf("GetLatestProcessedLedger: got %d, want >= %d", latest, ledger)
	}
}

// TestGetRecentEventsIssuerScope covers the optional issuer filter added for
// issue #1115: a filtered call returns only events on that account's own
// invoices, an empty issuer still returns the protocol-wide feed, and an event
// that refers to no invoice is never attributed to an issuer.
func TestGetRecentEventsIssuerScope(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	const (
		issuerA = "GBV3KE6L2A6BTZEYCY24PLMKDRJLIQJHCTE3DQAZDD2GEEGOK4LYW4G6"
		issuerB = "GAQYZGKFIEEO2CFFTP7AQMV6QUPZL3ZACKWRGBH7C7PW2ZNV52G2CO5A"
	)

	stamp := time.Now().UnixNano()
	invoiceA := fmt.Sprintf("scope-a-%d", stamp)
	invoiceB := fmt.Sprintf("scope-b-%d", stamp)
	eventA := fmt.Sprintf("event-scope-a-%d", stamp)
	eventB := fmt.Sprintf("event-scope-b-%d", stamp)
	eventOrphan := fmt.Sprintf("event-scope-orphan-%d", stamp)

	for _, seed := range []struct {
		id, issuer string
	}{{invoiceA, issuerA}, {invoiceB, issuerB}} {
		inv := newTestInvoice(seed.id)
		inv.Issuer = seed.issuer
		if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
			t.Fatalf("InsertInvoice(%s): %v", seed.id, err)
		}
	}

	contractID := "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C"
	seedEvent := func(eventID, invoiceID string) {
		t.Helper()
		var data map[string]string
		if invoiceID == "" {
			// A pool-level event: no invoice reference at all.
			data = map[string]string{"kind": "pool_deposit"}
		} else {
			data = map[string]string{"invoice_id": invoiceID}
		}
		if err := LogEvent(ctx, Pool, eventID, contractID, 500000, time.Now().Unix(), "invoice_funded", data); err != nil {
			t.Fatalf("LogEvent(%s): %v", eventID, err)
		}
	}
	seedEvent(eventA, invoiceA)
	seedEvent(eventB, invoiceB)
	seedEvent(eventOrphan, "")

	t.Cleanup(func() {
		if Pool == nil {
			return
		}
		for _, id := range []string{eventA, eventB, eventOrphan} {
			_, _ = Pool.Exec(ctx, "DELETE FROM events_log WHERE event_id = $1", id)
		}
		for _, id := range []string{invoiceA, invoiceB} {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	byEventID := func(events []*EventLog) map[string]*EventLog {
		out := make(map[string]*EventLog, len(events))
		for _, ev := range events {
			out[ev.EventID] = ev
		}
		return out
	}

	scoped, err := GetRecentEvents(ctx, 200, issuerA)
	if err != nil {
		t.Fatalf("GetRecentEvents(issuer=%q): %v", issuerA, err)
	}
	got := byEventID(scoped)
	if _, ok := got[eventA]; !ok {
		t.Errorf("issuer A: expected its own event %q in results", eventA)
	}
	if _, ok := got[eventB]; ok {
		t.Errorf("issuer A: event on issuer B's invoice %q leaked into the feed", eventB)
	}
	if _, ok := got[eventOrphan]; ok {
		t.Errorf("issuer A: invoice-less event %q leaked into the feed", eventOrphan)
	}
	if ev := got[eventA]; ev != nil && ev.InvoiceIssuer != issuerA {
		t.Errorf("issuer A: got InvoiceIssuer %q, want %q", ev.InvoiceIssuer, issuerA)
	}

	wide, err := GetRecentEvents(ctx, 200, "")
	if err != nil {
		t.Fatalf("GetRecentEvents(issuer=\"\"): %v", err)
	}
	unscoped := byEventID(wide)
	for _, eventID := range []string{eventA, eventB, eventOrphan} {
		if _, ok := unscoped[eventID]; !ok {
			t.Errorf("unscoped feed: expected %q to be present", eventID)
		}
	}
	if ev := unscoped[eventOrphan]; ev != nil && ev.InvoiceIssuer != "" {
		t.Errorf("unscoped feed: got InvoiceIssuer %q for an invoice-less event, want empty", ev.InvoiceIssuer)
	}

	// An issuer that has never issued an invoice gets an empty feed, not an
	// error and not the protocol-wide list.
	const issuerWithoutInvoices = "GCKNYAGAVRJWFHBFSS7DDRXOOODUEMRFQ5RE3P2R32YYOGBLNZ2ZBYZG"
	none, err := GetRecentEvents(ctx, 200, issuerWithoutInvoices)
	if err != nil {
		t.Fatalf("GetRecentEvents(unknown issuer): %v", err)
	}
	if len(none) != 0 {
		names := make([]string, 0, len(none))
		for _, ev := range none {
			names = append(names, ev.EventID+"@"+ev.InvoiceIssuer)
		}
		t.Errorf("unknown issuer: got %d events, want 0 (%v)", len(none), names)
	}
}

func TestCheckpoint(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	original, err := GetCheckpoint(ctx)
	if err != nil {
		t.Fatalf("GetCheckpoint (baseline): %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_ = UpsertCheckpoint(ctx, original)
		}
	})

	if err := UpsertCheckpoint(ctx, 42); err != nil {
		t.Fatalf("UpsertCheckpoint (insert): %v", err)
	}
	got, err := GetCheckpoint(ctx)
	if err != nil {
		t.Fatalf("GetCheckpoint: %v", err)
	}
	if got != 42 {
		t.Errorf("GetCheckpoint: got %d, want 42", got)
	}

	// UpsertCheckpoint must update the existing row rather than erroring on
	// conflict.
	if err := UpsertCheckpoint(ctx, 99); err != nil {
		t.Fatalf("UpsertCheckpoint (update): %v", err)
	}
	got, err = GetCheckpoint(ctx)
	if err != nil {
		t.Fatalf("GetCheckpoint after update: %v", err)
	}
	if got != 99 {
		t.Errorf("GetCheckpoint after update: got %d, want 99", got)
	}
}

func TestFinalizedLedgerCheckpoint(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	originalLedger, originalHash, err := GetFinalizedLedger(ctx)
	if err != nil {
		t.Fatalf("GetFinalizedLedger (baseline): %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_ = UpsertFinalizedLedger(ctx, originalLedger, originalHash)
		}
	})

	if err := UpsertFinalizedLedger(ctx, 123, "hash-123"); err != nil {
		t.Fatalf("UpsertFinalizedLedger: %v", err)
	}
	ledger, hash, err := GetFinalizedLedger(ctx)
	if err != nil {
		t.Fatalf("GetFinalizedLedger: %v", err)
	}
	if ledger != 123 || hash != "hash-123" {
		t.Errorf("GetFinalizedLedger = (%d, %q), want (123, hash-123)", ledger, hash)
	}

	// An update must replace both values while preserving the checkpoint
	// value stored in the same row.
	checkpoint, err := GetCheckpoint(ctx)
	if err != nil {
		t.Fatalf("GetCheckpoint before update: %v", err)
	}
	if err := UpsertFinalizedLedger(ctx, 124, "hash-124"); err != nil {
		t.Fatalf("UpsertFinalizedLedger (update): %v", err)
	}
	ledger, hash, err = GetFinalizedLedger(ctx)
	if err != nil {
		t.Fatalf("GetFinalizedLedger after update: %v", err)
	}
	if ledger != 124 || hash != "hash-124" {
		t.Errorf("GetFinalizedLedger after update = (%d, %q), want (124, hash-124)", ledger, hash)
	}
	checkpointAfter, err := GetCheckpoint(ctx)
	if err != nil {
		t.Fatalf("GetCheckpoint after update: %v", err)
	}
	if checkpointAfter != checkpoint {
		t.Errorf("checkpoint value changed from %d to %d while updating the finalized hash", checkpoint, checkpointAfter)
	}
}

func TestUpdateInvoiceAttestation(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("attest-test%d", time.Now().UnixNano())
	inv := &DbInvoice{
		ID:           id,
		Issuer:       "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
		Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
		FaceValue:    "1000000000",
		DiscountBps:  0,
		FundedAmount: "0",
		DueDate:      time.Now().Add(30 * 24 * time.Hour).Unix(),
		Status:       "Created",
		CreatedAt:    time.Now().Unix(),
	}

	if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	// Attestation fields should start as nil
	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v, got=%v", err, got)
	}
	if got.AttestationAgentID != nil {
		t.Errorf("AttestationAgentID: expected nil, got %v", *got.AttestationAgentID)
	}
	if got.RiskScoreBps != nil {
		t.Errorf("RiskScoreBps: expected nil, got %v", *got.RiskScoreBps)
	}

	// Update attestation
	agentID := "agent_underwrite"
	evidenceHash := "abc123"
	riskScoreBps := 3500
	attestedAt := time.Now().Unix()

	err = UpdateInvoiceAttestation(ctx, Pool, id, agentID, evidenceHash, riskScoreBps, attestedAt)
	if err != nil {
		t.Fatalf("UpdateInvoiceAttestation: %v", err)
	}

	// Verify attestation fields are populated
	got, err = GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID after attestation: err=%v, got=%v", err, got)
	}
	if got.AttestationAgentID == nil || *got.AttestationAgentID != agentID {
		t.Errorf("AttestationAgentID: got %v, want %q", got.AttestationAgentID, agentID)
	}
	if got.RiskScoreBps == nil || *got.RiskScoreBps != riskScoreBps {
		t.Errorf("RiskScoreBps: got %v, want %d", got.RiskScoreBps, riskScoreBps)
	}
	if got.EvidenceHash == nil || *got.EvidenceHash != evidenceHash {
		t.Errorf("EvidenceHash: got %v, want %q", got.EvidenceHash, evidenceHash)
	}
	if got.AttestedAt == nil || *got.AttestedAt != attestedAt {
		t.Errorf("AttestedAt: got %v, want %d", got.AttestedAt, attestedAt)
	}
}

// TestInvoiceCheckConstraints proves the migration 012 CHECK constraints reject
// values the application code would otherwise silently accept.
func TestInvoiceCheckConstraints(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("constraint-test%d", time.Now().UnixNano())
	if _, err := InsertInvoice(ctx, Pool, newTestInvoice(id)); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	cases := []struct {
		name  string
		query string
	}{
		{"invalid status", `UPDATE invoices SET status = 'Bogus' WHERE id = $1`},
		{"discount_bps above 5000", `UPDATE invoices SET discount_bps = 5001 WHERE id = $1`},
		{"negative discount_bps", `UPDATE invoices SET discount_bps = -1 WHERE id = $1`},
		{"risk_score_bps above 10000", `UPDATE invoices SET risk_score_bps = 10001 WHERE id = $1`},
		{"negative risk_score_bps", `UPDATE invoices SET risk_score_bps = -1 WHERE id = $1`},
		{"negative face_value", `UPDATE invoices SET face_value = -1 WHERE id = $1`},
		{"negative funded_amount", `UPDATE invoices SET funded_amount = -1 WHERE id = $1`},
		{"funded_amount above face_value", `UPDATE invoices SET funded_amount = face_value + 1 WHERE id = $1`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Pool.Exec(ctx, tc.query, id); err == nil {
				t.Errorf("%s: expected constraint violation, got nil error", tc.name)
			}
		})
	}
}

// TestPoolSnapshotsConstraints proves pool_snapshots is locked to its single
// id = 1 row and that utilization_rate_bps stays within 0-10000.
func TestPoolSnapshotsConstraints(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	if _, err := Pool.Exec(ctx, `INSERT INTO pool_snapshots (id) VALUES (2)`); err == nil {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM pool_snapshots WHERE id = 2")
		}
		t.Error("second pool_snapshots row: expected constraint violation, got nil error")
	}
	if _, err := Pool.Exec(ctx, `UPDATE pool_snapshots SET utilization_rate_bps = 10001 WHERE id = 1`); err == nil {
		t.Error("utilization_rate_bps above 10000: expected constraint violation, got nil error")
	}
}

// TestCheckpointValueConstraint proves negative indexer checkpoints are rejected.
func TestCheckpointValueConstraint(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	if _, err := Pool.Exec(ctx, `UPDATE indexer_checkpoint SET value = -1 WHERE key = 'latest_processed_ledger'`); err == nil {
		t.Error("negative checkpoint value: expected constraint violation, got nil error")
	}
}

func TestEventCursorRoundTrip(t *testing.T) {
	c := EventCursor{LedgerClosedAt: 1700000000, Ledger: 42, ID: 7, EventID: "evt-1"}
	enc := EncodeEventCursor(c)
	got, err := DecodeEventCursor(enc)
	if err != nil {
		t.Fatalf("DecodeEventCursor: %v", err)
	}
	if got != c {
		t.Fatalf("round trip mismatch: got %+v want %+v", got, c)
	}
	if _, err := DecodeEventCursor("not-base64!!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	if _, err := DecodeEventCursor("e30"); err == nil {
		t.Fatal("expected error for missing fields")
	}
}

func TestGetRecentEventsPage_AndInvoiceEvents(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	now := time.Now().Unix()
	issuer := "GISSUEREVENTPAGE1234567890123456789012345678901234"
	buyer := "GBUYEREVENTPAGE12345678901234567890123456789012345"
	invoiceID := fmt.Sprintf("evt-page-%d", time.Now().UnixNano())
	inv := newTestInvoice(invoiceID)
	inv.Issuer = issuer
	inv.Buyer = buyer
	if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM events_log WHERE data->>'invoice_id' = $1", invoiceID)
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", invoiceID)
		}
	})

	e1 := fmt.Sprintf("evt1-%d", now)
	e2 := fmt.Sprintf("evt2-%d", now)
	e3 := fmt.Sprintf("evt3-%d", now)
	payload := map[string]string{"invoice_id": invoiceID}
	if err := LogEventWithTxHash(ctx, Pool, e1, "aabbcc", "CCONTRACT", 100, now-2, "inv_created", payload); err != nil {
		t.Fatalf("LogEventWithTxHash e1: %v", err)
	}
	if err := LogEventWithTxHash(ctx, Pool, e2, "aabbcc", "CCONTRACT", 101, now-1, "inv_funded", payload); err != nil {
		t.Fatalf("LogEventWithTxHash e2: %v", err)
	}
	if err := LogEventWithTxHash(ctx, Pool, e3, "ddeeff001122", "CCONTRACT", 102, now, "inv_repaid", payload); err != nil {
		t.Fatalf("LogEventWithTxHash e3: %v", err)
	}

	page1, next, err := GetRecentEventsPage(ctx, 2, "", nil)
	if err != nil {
		t.Fatalf("GetRecentEventsPage page1: %v", err)
	}
	if len(page1) != 2 {
		t.Fatalf("page1 len=%d want 2", len(page1))
	}
	if next == "" {
		t.Fatal("expected next cursor")
	}
	cur, err := DecodeEventCursor(next)
	if err != nil {
		t.Fatalf("DecodeEventCursor: %v", err)
	}
	page2, _, err := GetRecentEventsPage(ctx, 2, "", &cur)
	if err != nil {
		t.Fatalf("GetRecentEventsPage page2: %v", err)
	}
	if len(page2) == 0 {
		t.Fatal("expected page2 results")
	}

	filtered, _, err := GetRecentEventsPage(ctx, 10, issuer, nil)
	if err != nil {
		t.Fatalf("GetRecentEventsPage filtered: %v", err)
	}
	found := false
	for _, ev := range filtered {
		if ev.EventID == e1 || ev.EventID == e2 || ev.EventID == e3 {
			found = true
		}
	}
	if !found {
		t.Fatal("expected filtered events for issuer")
	}

	byTx, err := GetEventsByTxHash(ctx, "aabbcc")
	if err != nil {
		t.Fatalf("GetEventsByTxHash: %v", err)
	}
	if len(byTx) < 2 {
		t.Fatalf("GetEventsByTxHash len=%d want >=2", len(byTx))
	}

	invEvents, err := GetInvoiceEvents(ctx, invoiceID)
	if err != nil {
		t.Fatalf("GetInvoiceEvents: %v", err)
	}
	if len(invEvents) != 3 {
		t.Fatalf("GetInvoiceEvents len=%d want 3", len(invEvents))
	}
	if invEvents[0].EventType != "inv_created" {
		t.Fatalf("expected chronological order, got %s", invEvents[0].EventType)
	}

	empty, err := GetInvoiceEvents(ctx, "no-such-invoice")
	if err != nil {
		t.Fatalf("GetInvoiceEvents empty: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected empty, got %d", len(empty))
	}
}

func TestGetIndexerWatermark(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	now := time.Now().Unix()
	eventID := fmt.Sprintf("wm-%d", now)
	prev, _ := GetCheckpoint(ctx)
	if err := UpsertCheckpoint(ctx, 777); err != nil {
		t.Fatalf("UpsertCheckpoint: %v", err)
	}
	if err := LogEvent(ctx, Pool, eventID, "CCONTRACT", 777, now, "wm_test", map[string]string{"k": "v"}); err != nil {
		t.Fatalf("LogEvent: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM events_log WHERE event_id = $1", eventID)
			if prev > 0 {
				_ = UpsertCheckpoint(context.Background(), prev)
			}
		}
	})
	wm, err := GetIndexerWatermark(ctx)
	if err != nil {
		t.Fatalf("GetIndexerWatermark: %v", err)
	}
	if wm.ProcessedLedger == 0 {
		t.Fatal("expected non-zero watermark")
	}
	if wm.ProcessedLedgerClosedAt == nil {
		t.Fatal("expected watermark close time")
	}
	latest, err := GetLatestProcessedLedger(ctx)
	if err != nil {
		t.Fatalf("GetLatestProcessedLedger: %v", err)
	}
	if latest < 777 {
		t.Fatalf("latest ledger=%d want >=777", latest)
	}
}

func TestRecordFailedEventAndProcessedLookup(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	eventID := fmt.Sprintf("failed-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM failed_events WHERE event_id = $1", eventID)
		}
	})

	topic := []string{"create", "invoice-id"}
	if err := RecordFailedEvent(ctx, eventID, "CCONTRACT", 456, topic, "raw-value", "invalid payload"); err != nil {
		t.Fatalf("RecordFailedEvent: %v", err)
	}
	if err := RecordFailedEvent(ctx, eventID, "CCONTRACT", 456, topic, "raw-value", "still invalid"); err != nil {
		t.Fatalf("RecordFailedEvent duplicate: %v", err)
	}

	var rawTopic []byte
	var rawValue, errorText string
	var attempts int
	if err := Pool.QueryRow(ctx, `
		SELECT raw_topic, raw_value, error_text, attempts
		FROM failed_events WHERE event_id = $1
	`, eventID).Scan(&rawTopic, &rawValue, &errorText, &attempts); err != nil {
		t.Fatalf("read failed event: %v", err)
	}
	var gotTopic []string
	if err := json.Unmarshal(rawTopic, &gotTopic); err != nil {
		t.Fatalf("decode stored topic: %v", err)
	}
	if len(gotTopic) != len(topic) || gotTopic[0] != topic[0] || gotTopic[1] != topic[1] {
		t.Errorf("stored topic = %v, want %v", gotTopic, topic)
	}
	if rawValue != "raw-value" || errorText != "still invalid" || attempts != 2 {
		t.Errorf("stored failed event = (%q, %q, %d), want (%q, %q, 2)", rawValue, errorText, attempts, "raw-value", "still invalid")
	}

	processed, err := AreEventsProcessed(ctx, []string{eventID})
	if err != nil {
		t.Fatalf("AreEventsProcessed: %v", err)
	}
	if !processed[eventID] {
		t.Error("failed event should be considered processed for deduplication")
	}
}
