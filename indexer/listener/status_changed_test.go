package listener

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"trusttrove/indexer/db"
	"trusttrove/indexer/webhook"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stellar/go-stellar-sdk/xdr"
)

type memStatusRow struct {
	status   string
	revision int64
}

func (r memStatusRow) Scan(dest ...any) error {
	*(dest[0].(*string)) = r.status
	*(dest[1].(*int64)) = r.revision
	return nil
}

type errScanRow struct{ err error }

func (r errScanRow) Scan(_ ...any) error { return r.err }

type memStatusQuerier struct {
	rows       map[string]*memStatusRow
	loggedIDs  []string
	loggedData []string
}

func (m *memStatusQuerier) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query")
}

func (m *memStatusQuerier) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	row, ok := m.rows[args[0].(string)]
	if !ok {
		return errScanRow{err: pgx.ErrNoRows}
	}
	return *row
}

func (m *memStatusQuerier) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.Contains(sql, "INSERT INTO events_log") {
		m.loggedIDs = append(m.loggedIDs, args[0].(string))
		m.loggedData = append(m.loggedData, string(args[6].([]byte)))
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	}
	toStatus := args[0].(string)
	rev := args[1].(int64)
	id := args[2].(string)
	row, ok := m.rows[id]
	if !ok || row.revision >= rev {
		return pgconn.NewCommandTag("UPDATE 0"), nil
	}
	row.status = toStatus
	row.revision = rev
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func makeContractEnumStatusScVal(status string) xdr.ScVal {
	sym := xdr.ScSymbol(status)
	vec := xdr.ScVec{xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &sym}}
	inner := &vec
	return xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &inner}
}

func makeStatusChangedEvent(eventID string, rawID []byte, from, to xdr.ScVal, revision uint64) SorobanEvent {
	idBytes := xdr.ScBytes(rawID)
	revU64 := xdr.Uint64(revision)
	vec := xdr.ScVec{from, to, xdr.ScVal{Type: xdr.ScValTypeScvU64, U64: &revU64}}
	inner := &vec
	return SorobanEvent{
		ID:             eventID,
		TxHash:         "tx-status-changed",
		ContractID:     "CA4O3MR7LWHRSUDBNU6FY6UDFFYBN7TGBZXBDZB4OYYXFYXIFJ6RJF6B",
		Ledger:         4200,
		LedgerClosedAt: time.Now().UTC().Format(time.RFC3339),
		Topic: []string{
			encodeSymbol("invoice_status_changed"),
			encodeScVal(xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &idBytes}),
		},
		Value: encodeScVal(xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &inner}),
	}
}

func captureWarnLogs(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(prev)
	fn()
	return buf.String()
}

func TestHandleInvoiceStatusChanged_InOrderDuplicateAndOutOfOrder(t *testing.T) {
	ctx := context.Background()
	rawID := bytes.Repeat([]byte{0xab}, 32)
	idHex := hex.EncodeToString(rawID)

	t.Run("in-order delivery advances monotonically with no warning", func(t *testing.T) {
		l := newTestListener()
		q := &memStatusQuerier{rows: map[string]*memStatusRow{idHex: {status: "Created", revision: 0}}}
		warns := captureWarnLogs(t, func() {
			ev1 := makeStatusChangedEvent("ev-1", rawID, makeContractEnumStatusScVal("Created"), makeContractEnumStatusScVal("Listed"), 1)
			if err := l.handleInvoiceStatusChanged(ctx, q, ev1, 1700000100, "invoice_status_changed", map[string]interface{}{}); err != nil {
				t.Fatalf("ev1: %v", err)
			}
			ev2 := makeStatusChangedEvent("ev-2", rawID, makeContractEnumStatusScVal("Listed"), makeContractEnumStatusScVal("Funded"), 2)
			if err := l.handleInvoiceStatusChanged(ctx, q, ev2, 1700000200, "invoice_status_changed", map[string]interface{}{}); err != nil {
				t.Fatalf("ev2: %v", err)
			}
		})
		if warns != "" {
			t.Fatalf("expected no warnings on in-order transitions, got %q", warns)
		}
		if got := q.rows[idHex]; got.status != "Funded" || got.revision != 2 {
			t.Fatalf("got (%q, rev %d), want (Funded, rev 2)", got.status, got.revision)
		}
		if !l.poolStatsDirty {
			t.Error("expected poolStatsDirty=true when invoice transitions to Funded")
		}
	})

	t.Run("duplicate and out-of-order delivery logs mismatch and ignores stale revisions", func(t *testing.T) {
		l := newTestListener()
		q := &memStatusQuerier{rows: map[string]*memStatusRow{idHex: {status: "Created", revision: 0}}}

		// Out-of-order: rev 3 (Funded -> Active) arrives while stored is Created (rev 0).
		ev3 := makeStatusChangedEvent("ev-3", rawID, makeContractEnumStatusScVal("Funded"), makeContractEnumStatusScVal("Active"), 3)
		warns := captureWarnLogs(t, func() {
			if err := l.handleInvoiceStatusChanged(ctx, q, ev3, 1700000300, "invoice_status_changed", map[string]interface{}{}); err != nil {
				t.Fatalf("ev3: %v", err)
			}
		})
		if !strings.Contains(warns, "from=Funded") || !strings.Contains(warns, "stored_status=Created") {
			t.Fatalf("mismatch warning must log both from and stored_status, got: %s", warns)
		}

		// Duplicate rev 3 and delayed out-of-order rev 1 & rev 2 must be ignored.
		afterWarns := captureWarnLogs(t, func() {
			for _, ev := range []SorobanEvent{
				makeStatusChangedEvent("ev-3-dup", rawID, makeContractEnumStatusScVal("Funded"), makeContractEnumStatusScVal("Active"), 3),
				makeStatusChangedEvent("ev-1-late", rawID, makeContractEnumStatusScVal("Created"), makeContractEnumStatusScVal("Listed"), 1),
				makeStatusChangedEvent("ev-2-late", rawID, makeContractEnumStatusScVal("Listed"), makeContractEnumStatusScVal("Funded"), 2),
			} {
				if err := l.handleInvoiceStatusChanged(ctx, q, ev, 1700000400, "invoice_status_changed", map[string]interface{}{}); err != nil {
					t.Fatalf("%s: %v", ev.ID, err)
				}
			}
		})
		if afterWarns != "" {
			t.Fatalf("stale/duplicate events must not log mismatch warnings, got %q", afterWarns)
		}
		if got := q.rows[idHex]; got.status != "Active" || got.revision != 3 {
			t.Fatalf("got (%q, rev %d), want (Active, rev 3)", got.status, got.revision)
		}
	})
}

func TestParseInvoiceStatusChangedEvent_FormatsAndErrors(t *testing.T) {
	rawID := bytes.Repeat([]byte{0xcd}, 32)
	u32Zero := xdr.Uint32(0)
	symListed := xdr.ScSymbol("Listed")
	ev := makeStatusChangedEvent(
		"ev-mixed",
		rawID,
		xdr.ScVal{Type: xdr.ScValTypeScvU32, U32: &u32Zero},
		xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &symListed},
		1,
	)
	id, from, to, rev, err := parseInvoiceStatusChangedEvent(ev)
	if err != nil {
		t.Fatalf("parseInvoiceStatusChangedEvent: %v", err)
	}
	if id != hex.EncodeToString(rawID) || from != "Created" || to != "Listed" || rev != 1 {
		t.Fatalf("got (%s, %s, %s, %d)", id, from, to, rev)
	}

	if _, _, _, _, err := parseInvoiceStatusChangedEvent(SorobanEvent{Topic: []string{encodeSymbol("invoice_status_changed")}}); err == nil {
		t.Fatal("expected error for missing topic[1]")
	}
	zeroRev := makeStatusChangedEvent("ev-zero", rawID, makeContractEnumStatusScVal("Created"), makeContractEnumStatusScVal("Listed"), 0)
	if _, _, _, _, err := parseInvoiceStatusChangedEvent(zeroRev); err == nil {
		t.Fatal("expected error for zero revision")
	}
}

func TestHandleEventInvoiceStatusChanged_Integration(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	rawID := make([]byte, 32)
	copy(rawID, []byte(fmt.Sprintf("sc-%d", time.Now().UnixNano())))
	idHex := hex.EncodeToString(rawID)

	inv := &db.DbInvoice{
		ID:           idHex,
		Issuer:       "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
		Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
		FaceValue:    "1000000000",
		FundedAmount: "0",
		DueDate:      time.Now().Add(24 * time.Hour).Unix(),
		Status:       "Created",
		CreatedAt:    time.Now().Unix(),
	}
	if _, err := db.InsertInvoice(ctx, db.Pool, inv); err != nil {
		t.Fatalf("InsertInvoice: %v", err)
	}

	ev2 := makeStatusChangedEvent(fmt.Sprintf("ev-sc-2-%d", time.Now().UnixNano()), rawID, makeContractEnumStatusScVal("Listed"), makeContractEnumStatusScVal("Funded"), 2)
	ev1 := makeStatusChangedEvent(fmt.Sprintf("ev-sc-1-%d", time.Now().UnixNano()), rawID, makeContractEnumStatusScVal("Created"), makeContractEnumStatusScVal("Listed"), 1)
	t.Cleanup(func() {
		if db.Pool != nil {
			_, _ = db.Pool.Exec(context.Background(), "DELETE FROM events_log WHERE event_id IN ($1, $2)", ev2.ID, ev1.ID)
			_, _ = db.Pool.Exec(context.Background(), "DELETE FROM invoices WHERE id = $1", idHex)
		}
	})

	l := newTestListener()
	l.dispatcher = webhook.NewDispatcher()

	warns := captureWarnLogs(t, func() {
		if err := l.handleEvent(ctx, ev2); err != nil {
			t.Fatalf("handleEvent(ev2): %v", err)
		}
	})
	if !strings.Contains(warns, "from=Listed") || !strings.Contains(warns, "stored_status=Created") {
		t.Fatalf("expected mismatch warning with from and stored_status, got: %s", warns)
	}

	if err := l.handleEvent(ctx, ev1); err != nil {
		t.Fatalf("handleEvent(ev1 stale): %v", err)
	}

	got, err := db.GetInvoiceByID(ctx, db.Pool, idHex)
	if err != nil || got == nil {
		t.Fatalf("GetInvoiceByID: err=%v got=%v", err, got)
	}
	if got.Status != "Funded" || got.StatusRevision != 2 {
		t.Fatalf("got (%q, rev %d), want (Funded, rev 2)", got.Status, got.StatusRevision)
	}
}
