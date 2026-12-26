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
		invoices, next, err := GetInvoicesCursor(ctx, "", issuer, "", 0, 0, after, 2)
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

	invoices, next, err := GetInvoicesCursor(context.Background(), "", "GNOINVOICESFORTHISISSUERXXXXXXXXXXXXXXXXXXXXXXXXXXXXX", "", 0, 0, nil, 10)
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

func TestGetInvoicesPageFiltered_ByFundingAsset(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	const (
		issuer     = "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
		assetUSDC  = "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"
		assetOther = "CAJWGUKDTTC3SKN4RAAY72J4DVIIYSCFHX6GIMNTT22ABMISJK4GBCEH"
	)
	suffix := time.Now().UnixNano()
	byAsset := map[string]string{
		fmt.Sprintf("asset-filter-a%d", suffix): assetUSDC,
		fmt.Sprintf("asset-filter-b%d", suffix): assetUSDC,
		fmt.Sprintf("asset-filter-c%d", suffix): assetUSDC,
		fmt.Sprintf("asset-filter-d%d", suffix): assetOther,
	}
	for id, asset := range byAsset {
		inv := &DbInvoice{
			ID:           id,
			Issuer:       issuer,
			Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
			FaceValue:    "500000000",
			FundedAmount: "0",
			DueDate:      time.Now().Add(30 * 24 * time.Hour).Unix(),
			Status:       "Created",
			CreatedAt:    time.Now().Unix(),
		}
		if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
			t.Fatalf("InsertInvoice %s: %v", id, err)
		}
		if _, err := Pool.Exec(ctx, "UPDATE invoices SET funding_asset = $1 WHERE id = $2", asset, id); err != nil {
			t.Fatalf("set funding_asset for %s: %v", id, err)
		}
	}
	t.Cleanup(func() {
		for id := range byAsset {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", id)
		}
	})

	// Page through the USDC invoices two at a time: the total reflects the
	// filter and every returned row matches it.
	seen := map[string]bool{}
	for offset := 0; offset < 4; offset += 2 {
		invoices, total, err := GetInvoicesPageFiltered(ctx, "", issuer, assetUSDC, 2, offset)
		if err != nil {
			t.Fatalf("GetInvoicesPageFiltered offset %d: %v", offset, err)
		}
		if total != 3 {
			t.Errorf("total with asset filter: got %d, want 3", total)
		}
		for _, inv := range invoices {
			if byAsset[inv.ID] != assetUSDC {
				t.Errorf("invoice %s does not match the asset filter", inv.ID)
			}
			if seen[inv.ID] {
				t.Errorf("invoice %s returned on more than one page", inv.ID)
			}
			seen[inv.ID] = true
		}
	}
	if len(seen) != 3 {
		t.Errorf("paged through %d USDC invoices, want 3", len(seen))
	}

	// An asset with no invoices yields an empty, non-nil page.
	invoices, total, err := GetInvoicesPageFiltered(ctx, "", issuer, "CA4O3MR7LWHRSUDBNU6FY6UDFFYBN7TGBZXBDZB4OYYXFYXIFJ6RJF6B", 10, 0)
	if err != nil {
		t.Fatalf("GetInvoicesPageFiltered unknown asset: %v", err)
	}
	if total != 0 || invoices == nil || len(invoices) != 0 {
		t.Errorf("unknown asset: got total=%d len=%d nil=%v, want an empty page", total, len(invoices), invoices == nil)
	}
}

func TestGetInvoicesCursor_CreatedAtRangeAndFundingAsset(t *testing.T) {
	skipIfNoDB(t)

	ctx := context.Background()
	issuer := "GCURSORRANGETESTXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX"
	asset := "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"
	base := time.Now().Unix()
	id := fmt.Sprintf("cursor-range-test-%d", time.Now().UnixNano())

	for _, tc := range []struct {
		id        string
		createdAt int64
	}{
		{id + "-old", base - 200},
		{id + "-in", base},
		{id + "-new", base + 200},
	} {
		inv := &DbInvoice{
			ID:           tc.id,
			Issuer:       issuer,
			Buyer:        "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
			FaceValue:    "500000000",
			FundedAmount: "0",
			DueDate:      base + 86400,
			Status:       "Created",
			CreatedAt:    tc.createdAt,
		}
		if _, err := InsertInvoice(ctx, Pool, inv); err != nil {
			t.Fatalf("InsertInvoice %s: %v", tc.id, err)
		}
		if _, err := Pool.Exec(ctx, "UPDATE invoices SET funding_asset = $1 WHERE id = $2", asset, tc.id); err != nil {
			t.Fatalf("set funding_asset for %s: %v", tc.id, err)
		}
		t.Cleanup(func() {
			_, _ = Pool.Exec(ctx, "DELETE FROM invoices WHERE id = $1", tc.id)
		})
	}

	invoices, _, err := GetInvoicesCursor(ctx, "", issuer, "", base-100, base+100, nil, 10)
	if err != nil {
		t.Fatalf("GetInvoicesCursor range: %v", err)
	}
	if len(invoices) != 1 || invoices[0].ID != id+"-in" {
		t.Fatalf("range result = %+v, want only %s", invoices, id+"-in")
	}
	if invoices[0].FundingAsset != asset {
		t.Errorf("FundingAsset = %q, want %q", invoices[0].FundingAsset, asset)
	}
}
