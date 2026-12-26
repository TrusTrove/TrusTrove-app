package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"trusttrove/indexer/db"
)

func TestHandleGetInvoices_InvalidStatusReturns400(t *testing.T) {
	h := readonlyTestHandler(t)
	for _, status := range []string{"funded", "Bogus", "CANCELLED"} {
		t.Run(status, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/invoices?status="+status, nil)
			rr := httptest.NewRecorder()
			h.HandleGetInvoices(rr, req)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d", rr.Code)
			}
			for _, valid := range validInvoiceStatuses {
				if !strings.Contains(rr.Body.String(), valid) {
					t.Errorf("error body %q does not list valid status %q", rr.Body.String(), valid)
				}
			}
		})
	}
}

func TestHandleGetPoolSnapshots_InvalidLimitReturns400(t *testing.T) {
	h := readonlyTestHandler(t)
	called := false
	h.getPoolSnapshotsFn = func(_ context.Context, _ int) ([]*db.DbPoolSnapshotHistory, error) {
		called = true
		return []*db.DbPoolSnapshotHistory{}, nil
	}

	for _, query := range []string{"limit=abc", "limit=0", "limit=-1", "limit=1.5"} {
		t.Run(query, func(t *testing.T) {
			called = false
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/pool/snapshots?"+query, nil)
			h.HandleGetPoolSnapshots(rr, req)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("%s: expected 400, got %d", query, rr.Code)
			}
			if called {
				t.Fatal("db function should not be called for an invalid limit")
			}
		})
	}
}

func TestHandleGetPoolSnapshots_ClampsLimitAbove500(t *testing.T) {
	h := readonlyTestHandler(t)
	var gotLimit int
	h.getPoolSnapshotsFn = func(_ context.Context, limit int) ([]*db.DbPoolSnapshotHistory, error) {
		gotLimit = limit
		return []*db.DbPoolSnapshotHistory{}, nil
	}

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/pool/snapshots?limit=1000", nil)
	h.HandleGetPoolSnapshots(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if gotLimit != 500 {
		t.Errorf("limit=1000: got %d, want clamped 500", gotLimit)
	}
}
