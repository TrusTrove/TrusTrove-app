package api

import (
	"context"
	"errors"
	"testing"

	"trusttrove/indexer/db"
)

func TestStampEventsAddsNetworkPassphrase(t *testing.T) {
	const np = "Test SDF Network ; September 2015"
	wrapped := stampEvents(func(context.Context, int, string) ([]*db.EventLog, error) {
		return []*db.EventLog{{ID: 1, EventID: "evt-1", ContractID: "C1", Ledger: 7, TxHash: "abc"}, nil}, nil
	}, np)

	events, err := wrapped(context.Background(), 10, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2", len(events))
	}
	ev := events[0]
	if ev.NetworkPassphrase != np || ev.ContractID != "C1" || ev.Ledger != 7 || ev.TxHash != "abc" || ev.EventID != "evt-1" {
		t.Errorf("provenance fields not preserved/stamped: %+v", ev)
	}
}

func TestStampInvoiceEventsPropagatesError(t *testing.T) {
	wrapped := stampInvoiceEvents(func(context.Context, string) ([]*db.EventLog, error) {
		return nil, context.Canceled
	}, "np")
	if _, err := wrapped(context.Background(), "inv"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}
