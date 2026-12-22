package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"trusttrove/indexer/db"
)

func getLedgerGaps(t *testing.T, h *APIHandler) *httptest.ResponseRecorder {
	h.cfg.RateLimitRPS = 100
	t.Helper()
	router, stop := NewRouter(h)
	t.Cleanup(stop)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ledger-gaps", nil))
	return rr
}

func TestLedgerGaps_ReportsCountAndList(t *testing.T) {
	h := newTestHandler(t)
	h.getLedgerGapsFn = func(context.Context) ([]db.LedgerGap, error) {
		return []db.LedgerGap{{FromLedger: 11, ToLedger: 19}, {FromLedger: 31, ToLedger: 31}}, nil
	}

	rr := getLedgerGaps(t, h)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{`"gap_count":2`, `"from_ledger":11`, `"to_ledger":19`, `"from_ledger":31`} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %s: %s", want, body)
		}
	}
}

func TestLedgerGaps_EmptyIsArrayNotNull(t *testing.T) {
	h := newTestHandler(t)
	h.getLedgerGapsFn = func(context.Context) ([]db.LedgerGap, error) { return nil, nil }

	rr := getLedgerGaps(t, h)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `"gap_count":0`) || !strings.Contains(rr.Body.String(), `"gaps":[]`) {
		t.Fatalf("expected empty gaps array, got %s", rr.Body.String())
	}
}

func TestLedgerGaps_StoreErrorIsGeneric500(t *testing.T) {
	h := newTestHandler(t)
	h.getLedgerGapsFn = func(context.Context) ([]db.LedgerGap, error) {
		return nil, errors.New("pq: relation indexer_ledger_ranges does not exist")
	}

	rr := getLedgerGaps(t, h)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "indexer_ledger_ranges") {
		t.Fatalf("backend detail leaked: %s", rr.Body.String())
	}
}
