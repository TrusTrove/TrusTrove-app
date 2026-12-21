package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
)

func TestHandleGetEvents_CursorPagination(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getIndexerWatermarkFn = func(context.Context) (*db.IndexerWatermark, error) {
		return &db.IndexerWatermark{ProcessedLedger: 99}, nil
	}
	cursor := db.EncodeEventCursor(db.EventCursor{LedgerClosedAt: 110, Ledger: 11, ID: 2, EventID: "evt-2"})
	h.getRecentEventsPageFn = func(_ context.Context, limit int, issuer string, after *db.EventCursor) ([]*db.EventLog, string, error) {
		if limit != 2 || issuer != "" {
			t.Fatalf("limit=%d issuer=%q", limit, issuer)
		}
		if after != nil {
			if after.ID != 2 || after.Ledger != 11 || after.LedgerClosedAt != 110 {
				t.Fatalf("unexpected cursor: %+v", *after)
			}
			return []*db.EventLog{{ID: 1, EventID: "evt-1", Ledger: 10, LedgerClosedAt: 100, EventType: "InvoiceCreated", Data: json.RawMessage(`{}`)}}, "", nil
		}
		return []*db.EventLog{
			{ID: 3, EventID: "evt-3", Ledger: 12, LedgerClosedAt: 120, EventType: "InvoiceCreated", Data: json.RawMessage(`{}`)},
			{ID: 2, EventID: "evt-2", Ledger: 11, LedgerClosedAt: 110, EventType: "InvoiceFunded", Data: json.RawMessage(`{}`)},
		}, cursor, nil
	}

	rr := httptest.NewRecorder()
	h.HandleGetEvents(rr, httptest.NewRequest(http.MethodGet, "/events?cursor=&limit=2", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("X-Indexer-Ledger") != "99" {
		t.Fatalf("watermark header missing: %v", rr.Header())
	}
	var body struct {
		Data       []db.EventLog `json:"data"`
		Limit      int           `json:"limit"`
		NextCursor *string       `json:"next_cursor"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 2 || body.Limit != 2 || body.NextCursor == nil || *body.NextCursor == "" {
		t.Fatalf("unexpected body: %+v", body)
	}

	rr2 := httptest.NewRecorder()
	h.HandleGetEvents(rr2, httptest.NewRequest(http.MethodGet, "/events?cursor="+*body.NextCursor+"&limit=2", nil))
	if rr2.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr2.Code, rr2.Body.String())
	}
	var body2 struct {
		Data       []db.EventLog `json:"data"`
		NextCursor *string       `json:"next_cursor"`
	}
	if err := json.Unmarshal(rr2.Body.Bytes(), &body2); err != nil {
		t.Fatal(err)
	}
	if len(body2.Data) != 1 || body2.NextCursor != nil {
		t.Fatalf("unexpected second page: %+v", body2)
	}
}

func TestHandleGetEvents_InvalidCursorReturns400(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getRecentEventsPageFn = func(context.Context, int, string, *db.EventCursor) ([]*db.EventLog, string, error) {
		t.Fatal("should not be called")
		return nil, "", nil
	}
	rr := httptest.NewRecorder()
	h.HandleGetEvents(rr, httptest.NewRequest(http.MethodGet, "/events?cursor=not-base64!!", nil))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestHandleGetInvoiceEvents(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getInvoiceByIDFn = func(_ context.Context, id string) (*db.DbInvoice, error) {
		return &db.DbInvoice{ID: id}, nil
	}
	h.getInvoiceEventsFn = func(_ context.Context, id string) ([]*db.EventLog, error) {
		if id != "inv1" {
			t.Fatalf("id=%s", id)
		}
		return []*db.EventLog{{ID: 7, EventID: "evt-7", EventType: "InvoiceCreated", Data: json.RawMessage(`{"invoice_id":"inv1"}`)}}, nil
	}
	h.getIndexerWatermarkFn = func(context.Context) (*db.IndexerWatermark, error) {
		ts := int64(55)
		return &db.IndexerWatermark{ProcessedLedger: 10, ProcessedLedgerClosedAt: &ts}, nil
	}

	req := httptest.NewRequest(http.MethodGet, "/invoices/inv1/events", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "inv1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()
	h.HandleGetInvoiceEvents(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("X-Indexer-Ledger") != "10" {
		t.Fatalf("missing watermark")
	}
	var events []db.EventLog
	if err := json.Unmarshal(rr.Body.Bytes(), &events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].EventID != "evt-7" {
		t.Fatalf("events=%+v", events)
	}
}

func TestHandleGetInvoiceEvents_Empty(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getInvoiceByIDFn = func(_ context.Context, id string) (*db.DbInvoice, error) { return &db.DbInvoice{ID: id}, nil }
	h.getInvoiceEventsFn = func(context.Context, string) ([]*db.EventLog, error) { return nil, nil }
	h.getIndexerWatermarkFn = func(context.Context) (*db.IndexerWatermark, error) { return &db.IndexerWatermark{}, nil }

	req := httptest.NewRequest(http.MethodGet, "/invoices/inv1/events", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "inv1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()
	h.HandleGetInvoiceEvents(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != "[]\n" {
		t.Fatalf("body=%q", rr.Body.String())
	}
}

func TestHandleGetInvoiceEvents_NotFound(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getInvoiceByIDFn = func(context.Context, string) (*db.DbInvoice, error) { return nil, nil }
	req := httptest.NewRequest(http.MethodGet, "/invoices/missing/events", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "missing")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()
	h.HandleGetInvoiceEvents(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status=%d", rr.Code)
	}
}

func TestHandleGetPoolStats_SetsWatermark(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getPoolStatsFn = func(context.Context) (*db.DbPoolStats, error) { return &db.DbPoolStats{}, nil }
	h.getIndexerWatermarkFn = func(context.Context) (*db.IndexerWatermark, error) {
		return &db.IndexerWatermark{ProcessedLedger: 123}, nil
	}
	rr := httptest.NewRecorder()
	h.HandleGetPoolStats(rr, httptest.NewRequest(http.MethodGet, "/pool/stats", nil))
	if rr.Header().Get("X-Indexer-Ledger") != "123" {
		t.Fatalf("missing watermark header: %v", rr.Header())
	}
}

func TestHandleGetPoolExposureByIssuer(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getIndexerWatermarkFn = func(context.Context) (*db.IndexerWatermark, error) {
		return &db.IndexerWatermark{ProcessedLedger: 5}, nil
	}
	h.getPoolExposureByIssuerFn = func(context.Context) ([]*db.PoolExposureByIssuer, error) {
		return []*db.PoolExposureByIssuer{{Issuer: "GA", ActivePrincipal: "100", InvoiceCount: 2, ShareOfTotalBps: 10000}}, nil
	}
	rr := httptest.NewRecorder()
	h.HandleGetPoolExposureByIssuer(rr, httptest.NewRequest(http.MethodGet, "/pool/exposure-by-issuer", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("X-Indexer-Ledger") != "5" {
		t.Fatalf("missing watermark")
	}
	var got []db.PoolExposureByIssuer
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Issuer != "GA" || got[0].ActivePrincipal != "100" || got[0].InvoiceCount != 2 || got[0].ShareOfTotalBps != 10000 {
		t.Fatalf("unexpected: %+v", got)
	}
}

func TestHandleGetPoolExposureByIssuer_Empty(t *testing.T) {
	h := readonlyTestHandler(t)
	h.getIndexerWatermarkFn = func(context.Context) (*db.IndexerWatermark, error) { return &db.IndexerWatermark{}, nil }
	h.getPoolExposureByIssuerFn = func(context.Context) ([]*db.PoolExposureByIssuer, error) { return nil, nil }
	rr := httptest.NewRecorder()
	h.HandleGetPoolExposureByIssuer(rr, httptest.NewRequest(http.MethodGet, "/pool/exposure-by-issuer", nil))
	if rr.Code != http.StatusOK || rr.Body.String() != "[]\n" {
		t.Fatalf("status=%d body=%q", rr.Code, rr.Body.String())
	}
}
