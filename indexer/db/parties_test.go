package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type stubRow struct {
	scanFn func(dest ...any) error
}

func (r stubRow) Scan(dest ...any) error {
	return r.scanFn(dest...)
}

type stubPartyQuerier struct {
	execCalls []string
	execArgs  [][]any
	execErr   error
	rowFn     func(sql string, args ...any) pgx.Row
}

func (q *stubPartyQuerier) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	q.execCalls = append(q.execCalls, sql)
	q.execArgs = append(q.execArgs, args)
	if q.execErr != nil {
		return pgconn.CommandTag{}, q.execErr
	}
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (q *stubPartyQuerier) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query call")
}

func (q *stubPartyQuerier) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return q.rowFn(sql, args...)
}

func TestPartyQueries_ValidationAndMockQuerier(t *testing.T) {
	ctx := context.Background()
	const addr = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"

	q := &stubPartyQuerier{}
	if err := UpsertPartyRegistration(ctx, q, "", "issuer", 100); err == nil {
		t.Fatal("expected error for empty registration address")
	}
	if err := UpsertPartyRegistration(ctx, q, addr, "admin", 100); err == nil {
		t.Fatal("expected error for invalid role")
	}
	if err := UpsertPartyVerification(ctx, q, "", true, 100); err == nil {
		t.Fatal("expected error for empty verification address")
	}
	if err := UpsertPartyRevoked(ctx, q, "", 100); err == nil {
		t.Fatal("expected error for empty revoked address")
	}
	if err := UpsertPartyReinstated(ctx, q, "", 100); err == nil {
		t.Fatal("expected error for empty reinstated address")
	}
	if err := UpsertPartyProfileUpdated(ctx, q, "", 100); err == nil {
		t.Fatal("expected error for empty profile_updated address")
	}

	if err := UpsertPartyRegistration(ctx, q, addr, "issuer", 100); err != nil {
		t.Fatalf("UpsertPartyRegistration: %v", err)
	}
	if err := UpsertPartyVerification(ctx, q, addr, true, 120); err != nil {
		t.Fatalf("UpsertPartyVerification(true): %v", err)
	}
	if err := UpsertPartyVerification(ctx, q, addr, false, 125); err != nil {
		t.Fatalf("UpsertPartyVerification(false): %v", err)
	}
	if err := UpsertPartyProfileUpdated(ctx, q, addr, 130); err != nil {
		t.Fatalf("UpsertPartyProfileUpdated: %v", err)
	}
	if err := UpsertPartyRevoked(ctx, q, addr, 140); err != nil {
		t.Fatalf("UpsertPartyRevoked: %v", err)
	}
	if err := UpsertPartyReinstated(ctx, q, addr, 150); err != nil {
		t.Fatalf("UpsertPartyReinstated: %v", err)
	}
	if len(q.execCalls) != 6 {
		t.Fatalf("execCalls = %d, want 6", len(q.execCalls))
	}

	q.execErr = errors.New("boom")
	if err := UpsertPartyRegistration(ctx, q, addr, "buyer", 160); err == nil {
		t.Fatal("expected registration exec error")
	}
	if err := UpsertPartyVerification(ctx, q, addr, true, 160); err == nil {
		t.Fatal("expected verification exec error")
	}
	if err := UpsertPartyRevoked(ctx, q, addr, 160); err == nil {
		t.Fatal("expected revoked exec error")
	}
	if err := UpsertPartyReinstated(ctx, q, addr, 160); err == nil {
		t.Fatal("expected reinstated exec error")
	}
	if err := UpsertPartyProfileUpdated(ctx, q, addr, 160); err == nil {
		t.Fatal("expected profile_updated exec error")
	}

	q.rowFn = func(_ string, _ ...any) pgx.Row {
		return stubRow{scanFn: func(_ ...any) error { return pgx.ErrNoRows }}
	}
	missing, err := GetParty(ctx, q, addr)
	if err != nil || missing != nil {
		t.Fatalf("GetParty missing = (%#v, %v), want (nil, nil)", missing, err)
	}

	role := "issuer"
	regAt := int64(100)
	verAt := int64(150)
	revAt := int64(140)
	reinAt := int64(150)
	profAt := int64(130)
	q.rowFn = func(sql string, _ ...any) pgx.Row {
		if strings.Contains(sql, "LEFT JOIN parties") {
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*int)) = 3
				*(dest[1].(*int)) = 2
				*(dest[2].(*int)) = 0
				*(dest[3].(*int)) = 1
				*(dest[4].(**float64)) = nil
				*(dest[5].(**string)) = &role
				*(dest[6].(*bool)) = true
				*(dest[7].(*bool)) = false
				*(dest[8].(**int64)) = &regAt
				*(dest[9].(**int64)) = &verAt
				*(dest[10].(**int64)) = &revAt
				*(dest[11].(**int64)) = &reinAt
				*(dest[12].(**int64)) = &profAt
				*(dest[13].(**int64)) = &reinAt
				return nil
			}}
		}
		return stubRow{scanFn: func(dest ...any) error {
			*(dest[0].(*string)) = addr
			*(dest[1].(**string)) = &role
			*(dest[2].(*bool)) = true
			*(dest[3].(*bool)) = false
			*(dest[4].(**int64)) = &regAt
			*(dest[5].(**int64)) = &verAt
			*(dest[6].(**int64)) = &revAt
			*(dest[7].(**int64)) = &reinAt
			*(dest[8].(**int64)) = &profAt
			*(dest[9].(*int64)) = reinAt
			return nil
		}}
	}

	party, err := GetParty(ctx, q, addr)
	if err != nil || party == nil || !party.Verified || party.Revoked || party.Role == nil || *party.Role != "issuer" {
		t.Fatalf("GetParty = (%#v, %v)", party, err)
	}
	history, err := GetPartyHistory(ctx, q, addr, 200)
	if err != nil || !history.Verified || history.Revoked || history.TotalInvoices != 3 {
		t.Fatalf("GetPartyHistory = (%#v, %v)", history, err)
	}

	q.rowFn = func(_ string, _ ...any) pgx.Row {
		return stubRow{scanFn: func(_ ...any) error { return errors.New("scan error") }}
	}
	if _, err := GetParty(ctx, q, addr); err == nil {
		t.Fatal("expected GetParty scan error")
	}
	if _, err := GetPartyHistory(ctx, q, addr, 200); err == nil {
		t.Fatal("expected GetPartyHistory scan error")
	}
}

func TestPartyRegistryLifecycle_Postgres(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	addr := fmt.Sprintf("GPARTYREG%047d", time.Now().UnixNano()%1_000_000_000)
	t.Cleanup(func() {
		_, _ = Pool.Exec(context.Background(), `DELETE FROM parties WHERE address = $1`, addr)
	})

	if err := UpsertPartyRegistration(ctx, Pool, addr, "issuer", 1000); err != nil {
		t.Fatalf("UpsertPartyRegistration: %v", err)
	}
	if err := UpsertPartyVerification(ctx, Pool, addr, true, 1100); err != nil {
		t.Fatalf("UpsertPartyVerification(true): %v", err)
	}
	if err := UpsertPartyProfileUpdated(ctx, Pool, addr, 1200); err != nil {
		t.Fatalf("UpsertPartyProfileUpdated: %v", err)
	}

	h1, err := GetPartyHistory(ctx, Pool, addr, 2000)
	if err != nil {
		t.Fatalf("GetPartyHistory after verify: %v", err)
	}
	if !h1.Verified || h1.Revoked || h1.Role == nil || *h1.Role != "issuer" || h1.ProfileUpdatedAt == nil || *h1.ProfileUpdatedAt != 1200 {
		t.Fatalf("unexpected verified party history: %#v", h1)
	}

	if err := UpsertPartyRevoked(ctx, Pool, addr, 1300); err != nil {
		t.Fatalf("UpsertPartyRevoked: %v", err)
	}
	h2, err := GetPartyHistory(ctx, Pool, addr, 2000)
	if err != nil {
		t.Fatalf("GetPartyHistory after revoke: %v", err)
	}
	if !h2.Revoked || h2.Verified || h2.RevokedAt == nil || *h2.RevokedAt != 1300 {
		t.Fatalf("expected revoked=true, verified=false; got %#v", h2)
	}

	if err := UpsertPartyReinstated(ctx, Pool, addr, 1400); err != nil {
		t.Fatalf("UpsertPartyReinstated: %v", err)
	}
	h3, err := GetPartyHistory(ctx, Pool, addr, 2000)
	if err != nil {
		t.Fatalf("GetPartyHistory after reinstate: %v", err)
	}
	if h3.Revoked || !h3.Verified || h3.ReinstatedAt == nil || *h3.ReinstatedAt != 1400 {
		t.Fatalf("expected revoked=false, verified=true; got %#v", h3)
	}
}
