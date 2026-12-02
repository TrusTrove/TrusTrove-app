package db

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestInvoiceCursorRoundTrip(t *testing.T) {
	want := InvoiceCursor{CreatedAt: 1790763125, ID: "inv:with:colons"}
	got, err := DecodeInvoiceCursor(EncodeInvoiceCursor(want))
	if err != nil {
		t.Fatalf("DecodeInvoiceCursor: %v", err)
	}
	if got != want {
		t.Errorf("round trip: got %+v, want %+v", got, want)
	}
}

func TestDecodeInvoiceCursor_Invalid(t *testing.T) {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	cases := map[string]string{
		"empty":          "",
		"not base64":     "!!not-base64!!",
		"no separator":   enc("nocolon"),
		"empty id":       enc("1790763125:"),
		"non-numeric ts": enc("abc:inv-1"),
		"negative ts":    enc("-5:inv-1"),
	}
	for name, cursor := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeInvoiceCursor(cursor); !errors.Is(err, ErrInvalidCursor) {
				t.Errorf("DecodeInvoiceCursor(%q): got %v, want ErrInvalidCursor", cursor, err)
			}
		})
	}
}

// Invoices sharing a created_at must each appear exactly once while paging,
// which offset pagination cannot guarantee and the (created_at, id) keyset
// does.
func TestGetInvoicesCursor_TraversesEqualTimestampsWithoutRepeats(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	issuer := "GCURSORTESTISSUERXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX"
	suffix := time.Now().UnixNano()
	sameSecond := time.Now().Unix()

	ids := make([]string, 0, 5)
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("cursor-test-%d-%d", suffix, i)
		createdAt := sameSecond
		if i == 4 {
			createdAt = sameSecond - 60 // one older row after the tied group
		}
		inv := &DbInvoice{
			ID:           id,
			Issuer:       issuer,
			Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
			FaceValue:    "500000000",
			FundedAmount: "0",
			DueDate:      time.Now().Add(30 * 24 * time.Hour).Unix(),
			Status:       "Created",
			CreatedAt:    createdAt,
		}
		if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
			t.Fatalf("InsertInvoice %s: %v", id, err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	seen := map[string]bool{}
	var order []string
	var after *InvoiceCursor
	for page := 0; page < 10; page++ {
		invoices, next, err := GetInvoicesCursor(ctx, "", issuer, after, 2)
		if err != nil {
			t.Fatalf("GetInvoicesCursor page %d: %v", page, err)
		}
		for _, inv := range invoices {
			if seen[inv.ID] {
				t.Fatalf("invoice %s returned twice", inv.ID)
			}
			seen[inv.ID] = true
			order = append(order, inv.ID)
		}
		if next == "" {
			break
		}
		c, err := DecodeInvoiceCursor(next)
		if err != nil {
			t.Fatalf("decode next cursor: %v", err)
		}
		after = &c
	}

	if len(order) != len(ids) {
		t.Fatalf("traversed %d invoices, want %d: %v", len(order), len(ids), order)
	}
	// Tied rows come newest-id first, then the older row last.
	want := []string{ids[3], ids[2], ids[1], ids[0], ids[4]}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("position %d: got %s, want %s", i, order[i], want[i])
		}
	}
}

func TestGetInvoicesCursor_EmptyResult(t *testing.T) {
	skipIfNoDB(t)

	invoices, next, err := GetInvoicesCursor(context.Background(), "", "GNOINVOICESFORTHISISSUERXXXXXXXXXXXXXXXXXXXXXXXXXXXXX", nil, 10)
	if err != nil {
		t.Fatalf("GetInvoicesCursor: %v", err)
	}
	if invoices == nil || len(invoices) != 0 {
		t.Errorf("want an empty non-nil slice, got %v", invoices)
	}
	if next != "" {
		t.Errorf("want no next cursor, got %q", next)
	}
}
