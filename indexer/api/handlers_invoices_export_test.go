package api

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"trusttrove/indexer/db"
)

func TestHandleExportInvoices_StreamsPages(t *testing.T) {
	issuer := "GBA3B74YLHZPDBAEWQMN7JV6SNM6O245JJJQXSLIEDNUGEJ6YCJS5RZ6"
	asset := "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"
	h := readonlyTestHandler(t)

	next := db.EncodeInvoiceCursor(db.InvoiceCursor{CreatedAt: 2, ID: "invoice-2"})
	calls := 0
	h.exportInvoicesPageFn = func(_ context.Context, gotStatus, gotIssuer, gotAsset string, from, to int64, after *db.InvoiceCursor, limit int) ([]*db.DbInvoice, string, error) {
		calls++
		if gotStatus != "Funded" || gotIssuer != issuer || gotAsset != asset {
			t.Fatalf("unexpected args: status=%q issuer=%q asset=%q", gotStatus, gotIssuer, gotAsset)
		}
		if from != 100 || to != 200 {
			t.Fatalf("unexpected created_at range: from=%d to=%d", from, to)
		}
		if limit != exportPageSize {
			t.Fatalf("unexpected page size: %d", limit)
		}
		switch calls {
		case 1:
			if after != nil {
				t.Fatalf("first page cursor = %+v, want nil", after)
			}
			return []*db.DbInvoice{{
				ID: "=1", Issuer: issuer, Buyer: "G...", Status: "Funded", FaceValue: "100",
				FundedAmount: "90", FundingAsset: asset, DueDate: 1, CreatedAt: 2,
			}}, next, nil
		case 2:
			if after == nil || after.CreatedAt != 2 || after.ID != "invoice-2" {
				t.Fatalf("second page cursor = %+v", after)
			}
			return []*db.DbInvoice{{
				ID: "invoice-3", Issuer: issuer, Buyer: "G...", Status: "Funded", FaceValue: "200",
				FundedAmount: "180", FundingAsset: asset, DueDate: 3, CreatedAt: 4,
			}}, "", nil
		default:
			t.Fatalf("unexpected extra page call %d", calls)
			return nil, "", nil
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/invoices/export?status=Funded&asset="+asset+"&from=100&to=200", nil)
	req = req.WithContext(WithUserAddress(req.Context(), issuer))
	rr := httptest.NewRecorder()
	h.HandleExportInvoices(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Fatalf("content-type=%q", ct)
	}
	if calls != 2 {
		t.Fatalf("page calls = %d, want 2", calls)
	}

	records, err := csv.NewReader(strings.NewReader(rr.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("CSV rows = %d, want 3 (header + 2 invoices): %s", len(records), rr.Body.String())
	}
	header := records[0]
	assetCol := -1
	for i, name := range header {
		if name == "funding_asset" {
			assetCol = i
		}
	}
	if assetCol == -1 {
		t.Fatalf("missing funding_asset column: %v", header)
	}
	if records[1][0] != "'=1" {
		t.Fatalf("formula not escaped: %q", records[1][0])
	}
	if records[1][assetCol] != asset || records[2][assetCol] != asset {
		t.Fatalf("funding_asset column values = %q, %q; want %q", records[1][assetCol], records[2][assetCol], asset)
	}
	if records[2][0] != "invoice-3" {
		t.Fatalf("second page row id = %q", records[2][0])
	}
}

func TestHandleExportInvoices_ValidationAndAuth(t *testing.T) {
	issuer := "GBA3B74YLHZPDBAEWQMN7JV6SNM6O245JJJQXSLIEDNUGEJ6YCJS5RZ6"

	t.Run("unauthenticated", func(t *testing.T) {
		h := readonlyTestHandler(t)
		rr := httptest.NewRecorder()
		h.HandleExportInvoices(rr, httptest.NewRequest(http.MethodGet, "/invoices/export", nil))
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("unauth status=%d", rr.Code)
		}
	})

	badURLs := map[string]string{
		"invalid status": "/invoices/export?status=funded",
		"invalid asset":  "/invoices/export?asset=INVALID",
		"invalid from":   "/invoices/export?from=abc",
		"invalid to":     "/invoices/export?to=-1",
		"reversed range": "/invoices/export?from=200&to=100",
	}
	for name, url := range badURLs {
		t.Run(name, func(t *testing.T) {
			h := readonlyTestHandler(t)
			called := false
			h.exportInvoicesPageFn = func(context.Context, string, string, string, int64, int64, *db.InvoiceCursor, int) ([]*db.DbInvoice, string, error) {
				called = true
				return nil, "", nil
			}
			req := httptest.NewRequest(http.MethodGet, url, nil)
			req = req.WithContext(WithUserAddress(req.Context(), issuer))
			rr := httptest.NewRecorder()
			h.HandleExportInvoices(rr, req)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			if called {
				t.Fatal("db function should not be called for invalid input")
			}
			if name == "invalid status" && !strings.Contains(rr.Body.String(), "Created") {
				t.Fatalf("status error should list valid values: %s", rr.Body.String())
			}
		})
	}

	t.Run("forbidden issuer", func(t *testing.T) {
		h := readonlyTestHandler(t)
		req := httptest.NewRequest(http.MethodGet, "/invoices/export?issuer=GBA3B74YLHZPDBAEWQMN7JV6SNM6O245JJJQXSLIEDNUGEJ6YCJS5RZ6", nil)
		req = req.WithContext(WithUserAddress(req.Context(), "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN"))
		rr := httptest.NewRecorder()
		h.HandleExportInvoices(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("status=%d", rr.Code)
		}
	})

	t.Run("db error returns 500", func(t *testing.T) {
		h := readonlyTestHandler(t)
		h.exportInvoicesPageFn = func(context.Context, string, string, string, int64, int64, *db.InvoiceCursor, int) ([]*db.DbInvoice, string, error) {
			return nil, "", errors.New("export query failed")
		}
		req := httptest.NewRequest(http.MethodGet, "/invoices/export", nil)
		req = req.WithContext(WithUserAddress(req.Context(), issuer))
		rr := httptest.NewRecorder()
		h.HandleExportInvoices(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
	})
}
