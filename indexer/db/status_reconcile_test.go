package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type reconcileRow struct {
	status   string
	revision int64
	err      error
}

func (r reconcileRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*(dest[0].(*string)) = r.status
	*(dest[1].(*int64)) = r.revision
	return nil
}

type mockReconcileQuerier struct {
	invoices map[string]*reconcileRow
	queryErr error
	execErr  error
}

func newMockReconcileQuerier(id, status string, rev int64) *mockReconcileQuerier {
	m := &mockReconcileQuerier{invoices: map[string]*reconcileRow{}}
	if id != "" {
		m.invoices[id] = &reconcileRow{status: status, revision: rev}
	}
	return m
}

func (m *mockReconcileQuerier) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query call")
}

func (m *mockReconcileQuerier) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if m.queryErr != nil {
		return reconcileRow{err: m.queryErr}
	}
	id := args[0].(string)
	row, ok := m.invoices[id]
	if !ok {
		return reconcileRow{err: pgx.ErrNoRows}
	}
	return *row
}

func (m *mockReconcileQuerier) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	if m.execErr != nil {
		return pgconn.CommandTag{}, m.execErr
	}
	toStatus := args[0].(string)
	rev := args[1].(int64)
	id := args[2].(string)
	row, ok := m.invoices[id]
	if !ok || row.revision >= rev {
		return pgconn.NewCommandTag("UPDATE 0"), nil
	}
	row.status = toStatus
	row.revision = rev
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func TestReconcileInvoiceStatusChanged_MonotonicOrdering(t *testing.T) {
	ctx := context.Background()

	t.Run("in-order transitions advance monotonically without mismatch", func(t *testing.T) {
		q := newMockReconcileQuerier("inv-1", "Created", 0)
		steps := []struct {
			from, to string
			rev      int64
		}{
			{"Created", "Listed", 1},
			{"Listed", "Funded", 2},
			{"Funded", "Active", 3},
			{"Active", "Confirmed", 4},
			{"Confirmed", "Repaid", 5},
		}
		for _, s := range steps {
			res, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-1", s.from, s.to, s.rev)
			if err != nil {
				t.Fatalf("rev %d: unexpected error: %v", s.rev, err)
			}
			if !res.Applied || res.FromMismatch {
				t.Fatalf("rev %d: got Applied=%v FromMismatch=%v, want true/false", s.rev, res.Applied, res.FromMismatch)
			}
		}
		if got := q.invoices["inv-1"]; got.status != "Repaid" || got.revision != 5 {
			t.Fatalf("final state = (%q, %d), want (Repaid, 5)", got.status, got.revision)
		}
	})

	t.Run("duplicate and out-of-order revisions are ignored when stale", func(t *testing.T) {
		q := newMockReconcileQuerier("inv-2", "Created", 0)
		// Out-of-order: rev 2 arrives before rev 1 (Listed event missed).
		res, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-2", "Listed", "Funded", 2)
		if err != nil {
			t.Fatalf("apply rev 2: %v", err)
		}
		if !res.Applied || !res.FromMismatch || res.PreviousStatus != "Created" || res.PreviousRevision != 0 {
			t.Fatalf("unexpected rev 2 result: %+v", res)
		}
		// Duplicate rev 2 is ignored.
		dup, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-2", "Listed", "Funded", 2)
		if err != nil || dup.Applied {
			t.Fatalf("duplicate rev 2: err=%v applied=%v, want nil/false", err, dup.Applied)
		}
		// Delayed stale rev 1 is ignored; status remains Funded at revision 2.
		stale, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-2", "Created", "Listed", 1)
		if err != nil || stale.Applied {
			t.Fatalf("stale rev 1: err=%v applied=%v, want nil/false", err, stale.Applied)
		}
		if got := q.invoices["inv-2"]; got.status != "Funded" || got.revision != 2 {
			t.Fatalf("state after stale delivery = (%q, %d), want (Funded, 2)", got.status, got.revision)
		}
	})

	t.Run("validation and error paths", func(t *testing.T) {
		q := newMockReconcileQuerier("inv-3", "Created", 0)
		if _, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-3", "Created", "Listed", 0); err == nil {
			t.Fatal("expected error for zero revision")
		}
		if _, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-3", "Created", "Cancelled", 1); !errors.Is(err, ErrInvalidInvoiceTransition) {
			t.Fatalf("expected ErrInvalidInvoiceTransition, got %v", err)
		}
		if _, err := ReconcileInvoiceStatusChanged(ctx, q, "missing", "Created", "Listed", 1); !errors.Is(err, ErrInvoiceNotFound) {
			t.Fatalf("expected ErrInvoiceNotFound, got %v", err)
		}
		q.execErr = errors.New("write timeout")
		if _, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-3", "Created", "Listed", 1); err == nil {
			t.Fatal("expected exec error")
		}
		q.queryErr = errors.New("read timeout")
		if _, err := ReconcileInvoiceStatusChanged(ctx, q, "inv-3", "Created", "Listed", 1); err == nil {
			t.Fatal("expected query error")
		}
	})
}

func TestReconcileInvoiceStatusChanged_DB(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	id := fmt.Sprintf("reconcile-db-%d", time.Now().UnixNano())
	inv := newTestInvoice(id)
	if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(context.Background(), "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	// Out-of-order rev 2 arrives first while stored status is Created (rev 0).
	res, err := ReconcileInvoiceStatusChanged(ctx, Pool, id, "Listed", "Funded", 2)
	if err != nil {
		t.Fatalf("ReconcileInvoiceStatusChanged(rev=2): %v", err)
	}
	if !res.Applied || !res.FromMismatch || res.PreviousStatus != "Created" {
		t.Fatalf("rev 2 result = %+v, want Applied=true FromMismatch=true PreviousStatus=Created", res)
	}

	// Stale rev 1 and duplicate rev 2 must both be ignored.
	for _, tc := range []struct {
		from, to string
		rev      int64
	}{
		{"Created", "Listed", 1},
		{"Listed", "Funded", 2},
	} {
		ignored, err := ReconcileInvoiceStatusChanged(ctx, Pool, id, tc.from, tc.to, tc.rev)
		if err != nil {
			t.Fatalf("ReconcileInvoiceStatusChanged(rev=%d): %v", tc.rev, err)
		}
		if ignored.Applied {
			t.Fatalf("rev %d should have been ignored, got %+v", tc.rev, ignored)
		}
	}

	got, err := GetInvoiceByID(ctx, Pool, id)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v got=%v", err, got)
	}
	if got.Status != "Funded" || got.StatusRevision != 2 {
		t.Fatalf("GetInvoiceByID = (%q, rev %d), want (Funded, rev 2)", got.Status, got.StatusRevision)
	}
}
