package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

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
