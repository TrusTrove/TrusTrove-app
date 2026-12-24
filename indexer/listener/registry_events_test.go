package listener

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stellar/go-stellar-sdk/xdr"

	"trusttrove/indexer/db"
)

type memPartyState struct {
	role             string
	verified         bool
	revoked          bool
	registeredAt     int64
	verifiedAt       int64
	revokedAt        int64
	reinstatedAt     int64
	profileUpdatedAt int64
	updatedAt        int64
}

type memRegistryQuerier struct {
	parties map[string]*memPartyState
	events  map[string]string
}

func newMemRegistryQuerier() *memRegistryQuerier {
	return &memRegistryQuerier{
		parties: make(map[string]*memPartyState),
		events:  make(map[string]string),
	}
}

func (m *memRegistryQuerier) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	switch {
	case strings.Contains(sql, "INSERT INTO events_log"):
		eventID := args[0].(string)
		eventType := args[5].(string)
		m.events[eventID] = eventType
	case strings.Contains(sql, "INSERT INTO parties (address, role"):
		addr := args[0].(string)
		role := args[1].(string)
		at := args[2].(int64)
		p := m.ensure(addr)
		p.role = role
		if at > p.updatedAt {
			p.verified = false
			p.revoked = false
		}
		if p.registeredAt == 0 {
			p.registeredAt = at
		}
		if at > p.updatedAt {
			p.updatedAt = at
		}
	case strings.Contains(sql, "INSERT INTO parties (address, verified, revoked, verified_at, updated_at)"):
		addr := args[0].(string)
		verified := args[1].(bool)
		at := args[3].(int64)
		p := m.ensure(addr)
		p.verified = verified
		if verified {
			p.verifiedAt = at
		} else {
			p.verifiedAt = 0
		}
		if at > p.updatedAt {
			p.updatedAt = at
		}
	case strings.Contains(sql, "INSERT INTO parties (address, verified, revoked, revoked_at, updated_at)"):
		addr := args[0].(string)
		at := args[1].(int64)
		p := m.ensure(addr)
		p.verified = false
		p.revoked = true
		p.verifiedAt = 0
		p.revokedAt = at
		if at > p.updatedAt {
			p.updatedAt = at
		}
	case strings.Contains(sql, "INSERT INTO parties (address, verified, revoked, verified_at, reinstated_at, updated_at)"):
		addr := args[0].(string)
		at := args[1].(int64)
		p := m.ensure(addr)
		p.verified = true
		p.revoked = false
		p.verifiedAt = at
		p.reinstatedAt = at
		if at > p.updatedAt {
			p.updatedAt = at
		}
	case strings.Contains(sql, "INSERT INTO parties (address, verified, revoked, profile_updated_at, updated_at)"):
		addr := args[0].(string)
		at := args[1].(int64)
		p := m.ensure(addr)
		p.profileUpdatedAt = at
		if at > p.updatedAt {
			p.updatedAt = at
		}
	default:
		return pgconn.CommandTag{}, fmt.Errorf("unexpected SQL: %s", sql)
	}
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (m *memRegistryQuerier) ensure(addr string) *memPartyState {
	p, ok := m.parties[addr]
	if !ok {
		p = &memPartyState{}
		m.parties[addr] = p
	}
	return p
}

func (m *memRegistryQuerier) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query")
}

func (m *memRegistryQuerier) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row {
	return nil
}

func encodeBoolScVal(v bool) string {
	b := v
	return encodeScVal(xdr.ScVal{Type: xdr.ScValTypeScvBool, B: &b})
}

func encodeStringVecScVal(items ...string) string {
	vec := make(xdr.ScVec, 0, len(items))
	for _, s := range items {
		scStr := xdr.ScString(s)
		vec = append(vec, xdr.ScVal{Type: xdr.ScValTypeScvString, Str: &scStr})
	}
	ptr := &vec
	return encodeScVal(xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &ptr})
}

func TestHandleRegistryPartyEvents_Lifecycle(t *testing.T) {
	l := newTestListener()
	ctx := context.Background()
	mem := newMemRegistryQuerier()

	const issuer = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
	const buyer = "GA2KCVU3MXM4RABOPPBCQ4CLREFJBRS6VVRD2TNVRRAW2RBMAZ5XATUH"
	const contractID = "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C"

	mkEvent := func(id string, ledger int32, name, addr, val string) SorobanEvent {
		return SorobanEvent{
			ID:         id,
			ContractID: contractID,
			Ledger:     ledger,
			Topic:      []string{encodeSymbol(name), encodeScVal(makeAccountAddressScVal(addr))},
			Value:      val,
		}
	}

	if err := l.handleRegistrationEvent(ctx, mem, mkEvent("ev-1", 100, "issuer_registered", issuer, ""), 1000, "issuer_registered"); err != nil {
		t.Fatalf("issuer_registered: %v", err)
	}
	if err := l.handleRegistrationEvent(ctx, mem, mkEvent("ev-2", 101, "buyer_registered", buyer, ""), 1005, "buyer_registered"); err != nil {
		t.Fatalf("buyer_registered: %v", err)
	}
	if mem.parties[issuer].role != "issuer" || mem.parties[buyer].role != "buyer" {
		t.Fatalf("unexpected roles: issuer=%#v buyer=%#v", mem.parties[issuer], mem.parties[buyer])
	}

	if err := l.handleRegistryPartyEvent(ctx, mem, mkEvent("ev-3", 102, "profile_verified", issuer, encodeBoolScVal(true)), 1010, "profile_verified"); err != nil {
		t.Fatalf("profile_verified(true): %v", err)
	}
	if !mem.parties[issuer].verified || mem.parties[issuer].revoked || mem.parties[issuer].verifiedAt != 1010 {
		t.Fatalf("expected verified issuer: %#v", mem.parties[issuer])
	}

	if err := l.handleRegistryPartyEvent(ctx, mem, mkEvent("ev-4", 103, "profile_updated", issuer, encodeStringVecScVal("company_name", "tax_id")), 1020, "profile_updated"); err != nil {
		t.Fatalf("profile_updated(vec): %v", err)
	}
	voidVal := encodeScVal(xdr.ScVal{Type: xdr.ScValTypeScvVoid})
	if err := l.handleRegistryPartyEvent(ctx, mem, mkEvent("ev-4b", 104, "profile_updated", buyer, voidVal), 1025, "profile_updated"); err != nil {
		t.Fatalf("profile_updated(void): %v", err)
	}
	if mem.parties[issuer].profileUpdatedAt != 1020 || mem.parties[buyer].profileUpdatedAt != 1025 {
		t.Fatalf("unexpected profileUpdatedAt: issuer=%d buyer=%d", mem.parties[issuer].profileUpdatedAt, mem.parties[buyer].profileUpdatedAt)
	}

	if err := l.handleRegistryPartyEvent(ctx, mem, mkEvent("ev-5", 105, "address_revoked", issuer, ""), 1030, "address_revoked"); err != nil {
		t.Fatalf("address_revoked: %v", err)
	}
	if !mem.parties[issuer].revoked || mem.parties[issuer].verified || mem.parties[issuer].revokedAt != 1030 {
		t.Fatalf("expected revoked issuer: %#v", mem.parties[issuer])
	}

	if err := l.handleRegistryPartyEvent(ctx, mem, mkEvent("ev-6", 106, "address_reinstated", issuer, ""), 1040, "address_reinstated"); err != nil {
		t.Fatalf("address_reinstated: %v", err)
	}
	if mem.parties[issuer].revoked || !mem.parties[issuer].verified || mem.parties[issuer].reinstatedAt != 1040 {
		t.Fatalf("expected reinstated issuer: %#v", mem.parties[issuer])
	}

	if err := l.handleRegistryPartyEvent(ctx, mem, mkEvent("ev-7", 107, "profile_verified", issuer, encodeBoolScVal(false)), 1050, "profile_verified"); err != nil {
		t.Fatalf("profile_verified(false): %v", err)
	}
	if mem.parties[issuer].verified || mem.parties[issuer].revoked {
		t.Fatalf("expected unverified non-revoked issuer: %#v", mem.parties[issuer])
	}
}

func TestHandleRegistryPartyEvents_ValidationErrors(t *testing.T) {
	l := newTestListener()
	ctx := context.Background()
	mem := newMemRegistryQuerier()
	const addr = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"

	shortTopic := SorobanEvent{ID: "e1", Topic: []string{encodeSymbol("address_revoked")}}
	if err := l.handleRegistryPartyEvent(ctx, mem, shortTopic, 1000, "address_revoked"); err == nil {
		t.Fatal("expected error for short topic")
	}

	emptyVerify := SorobanEvent{
		ID:    "e2",
		Topic: []string{encodeSymbol("profile_verified"), encodeScVal(makeAccountAddressScVal(addr))},
	}
	if err := l.handleRegistryPartyEvent(ctx, mem, emptyVerify, 1000, "profile_verified"); err == nil {
		t.Fatal("expected error for empty profile_verified value")
	}

	nonBoolVerify := SorobanEvent{
		ID:    "e3",
		Topic: []string{encodeSymbol("profile_verified"), encodeScVal(makeAccountAddressScVal(addr))},
		Value: encodeSymbol("not_bool"),
	}
	if err := l.handleRegistryPartyEvent(ctx, mem, nonBoolVerify, 1000, "profile_verified"); err == nil {
		t.Fatal("expected error for non-bool profile_verified value")
	}

	badProfileUpdate := SorobanEvent{
		ID:    "e4",
		Topic: []string{encodeSymbol("profile_updated"), encodeScVal(makeAccountAddressScVal(addr))},
		Value: encodeBoolScVal(true),
	}
	if err := l.handleRegistryPartyEvent(ctx, mem, badProfileUpdate, 1000, "profile_updated"); err == nil {
		t.Fatal("expected error for non-vec profile_updated value")
	}
}

func TestHandleRegistryPartyEvents_Postgres(t *testing.T) {
	skipIfNoDB(t)
	l := newTestListener()
	ctx := context.Background()

	const addr = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
	prefix := fmt.Sprintf("reg-party-%d-", time.Now().UnixNano())
	eventIDs := []string{prefix + "1", prefix + "2", prefix + "3", prefix + "4", prefix + "5"}
	t.Cleanup(func() {
		if db.Pool != nil {
			_, _ = db.Pool.Exec(ctx, "DELETE FROM events_log WHERE event_id = ANY($1)", eventIDs)
			_, _ = db.Pool.Exec(ctx, "DELETE FROM parties WHERE address = $1", addr)
		}
	})

	baseTime := time.Now().UTC().Truncate(time.Second)
	events := []SorobanEvent{
		{ID: eventIDs[0], ContractID: "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C", Ledger: 2100, LedgerClosedAt: baseTime.Format(time.RFC3339), Topic: []string{encodeSymbol("issuer_registered"), encodeScVal(makeAccountAddressScVal(addr))}},
		{ID: eventIDs[1], ContractID: "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C", Ledger: 2101, LedgerClosedAt: baseTime.Add(10 * time.Second).Format(time.RFC3339), Topic: []string{encodeSymbol("profile_verified"), encodeScVal(makeAccountAddressScVal(addr))}, Value: encodeBoolScVal(true)},
		{ID: eventIDs[2], ContractID: "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C", Ledger: 2102, LedgerClosedAt: baseTime.Add(20 * time.Second).Format(time.RFC3339), Topic: []string{encodeSymbol("profile_updated"), encodeScVal(makeAccountAddressScVal(addr))}, Value: encodeStringVecScVal("legal_name")},
		{ID: eventIDs[3], ContractID: "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C", Ledger: 2103, LedgerClosedAt: baseTime.Add(30 * time.Second).Format(time.RFC3339), Topic: []string{encodeSymbol("address_revoked"), encodeScVal(makeAccountAddressScVal(addr))}},
	}
	for _, ev := range events {
		if err := l.handleEvent(ctx, ev); err != nil {
			t.Fatalf("handleEvent(%s): %v", ev.ID, err)
		}
	}
	hRevoked, err := db.GetPartyHistory(ctx, db.Pool, addr, baseTime.Add(60*time.Second).Unix())
	if err != nil || !hRevoked.Revoked || hRevoked.Verified {
		t.Fatalf("expected revoked history, got (%#v, %v)", hRevoked, err)
	}

	reinstateEv := SorobanEvent{ID: eventIDs[4], ContractID: "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C", Ledger: 2104, LedgerClosedAt: baseTime.Add(40 * time.Second).Format(time.RFC3339), Topic: []string{encodeSymbol("address_reinstated"), encodeScVal(makeAccountAddressScVal(addr))}}
	if err := l.handleEvent(ctx, reinstateEv); err != nil {
		t.Fatalf("handleEvent(address_reinstated): %v", err)
	}
	hReinstated, err := db.GetPartyHistory(ctx, db.Pool, addr, baseTime.Add(60*time.Second).Unix())
	if err != nil || hReinstated.Revoked || !hReinstated.Verified {
		t.Fatalf("expected reinstated history, got (%#v, %v)", hReinstated, err)
	}
}
