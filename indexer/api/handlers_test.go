package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"trusttrove/indexer/config"
	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
)

func TestHandleLedgerGapCount_Success(t *testing.T) {
	// Setup: inject a mock function that returns test gaps
	cfg := &config.Config{
		MonitorUsername: "admin",
		MonitorPassword: "secret",
	}
	h := &APIHandler{
		cfg: cfg,
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return []db.LedgerGap{
				{StartSeq: 100, EndSeq: 199, DiscoveredAt: time.Now()},
				{StartSeq: 300, EndSeq: 399, DiscoveredAt: time.Now()},
			}, nil
		},
	}

	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/v1/ledger-gaps/count", nil)
	req.SetBasicAuth("admin", "secret")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if resp["count"].(float64) != 2 {
		t.Errorf("expected count 2, got %v", resp["count"])
	}
	if resp["message"] != "gaps will be cleared after successful backfill" {
		t.Errorf("unexpected message: %v", resp["message"])
	}
}

func TestHandleLedgerGapCount_EmptyGaps(t *testing.T) {
	cfg := &config.Config{
		MonitorUsername: "admin",
		MonitorPassword: "secret",
	}
	h := &APIHandler{
		cfg: cfg,
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return []db.LedgerGap{}, nil
		},
	}

	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/v1/ledger-gaps/count", nil)
	req.SetBasicAuth("admin", "secret")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if resp["count"].(float64) != 0 {
		t.Errorf("expected count 0, got %v", resp["count"])
	}
}

func TestHandleLedgerGapCount_Unauthorized(t *testing.T) {
	cfg := &config.Config{
		MonitorUsername: "admin",
		MonitorPassword: "secret",
	}
	h := &APIHandler{
		cfg: cfg,
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return nil, nil
		},
	}

	mux, _ := NewRouter(h)

	// Request without credentials
	req := httptest.NewRequest(http.MethodGet, "/v1/ledger-gaps/count", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

func TestHandleLedgerGapCount_UnauthorizedWrongPassword(t *testing.T) {
	cfg := &config.Config{
		MonitorUsername: "admin",
		MonitorPassword: "secret",
	}
	h := &APIHandler{
		cfg: cfg,
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return nil, nil
		},
	}

	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/v1/ledger-gaps/count", nil)
	req.SetBasicAuth("admin", "wrongpassword")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

func TestHandleLedgerGapList_Success(t *testing.T) {
	cfg := &config.Config{
		MonitorUsername: "admin",
		MonitorPassword: "secret",
	}
	h := &APIHandler{
		cfg: cfg,
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return []db.LedgerGap{
				{StartSeq: 100, EndSeq: 199, DiscoveredAt: time.Now()},
			}, nil
		},
	}

	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/v1/ledger-gaps/list", nil)
	req.SetBasicAuth("admin", "secret")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if resp["total"].(float64) != 1 {
		t.Errorf("expected total 1, got %v", resp["total"])
	}
}

func TestHandleLedgerGapList_Unauthorized(t *testing.T) {
	cfg := &config.Config{
		MonitorUsername: "admin",
		MonitorPassword: "secret",
	}
	h := &APIHandler{
		cfg: cfg,
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return nil, nil
		},
	}

	mux, _ := NewRouter(h)

	// Request without credentials
	req := httptest.NewRequest(http.MethodGet, "/v1/ledger-gaps/list", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

func TestHandleLedgerGapList_UnauthorizedWrongUsername(t *testing.T) {
	cfg := &config.Config{
		MonitorUsername: "admin",
		MonitorPassword: "secret",
	}
	h := &APIHandler{
		cfg: cfg,
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return nil, nil
		},
	}

	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/v1/ledger-gaps/list", nil)
	req.SetBasicAuth("wronguser", "secret")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

func TestHealthEndpoint(t *testing.T) {
	h := &APIHandler{cfg: &config.Config{}}
	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["status"] != "ok" {
		t.Errorf("expected status ok, got %s", resp["status"])
	}
}

func TestReadyEndpoint_NotReady(t *testing.T) {
	h := &APIHandler{
		cfg: &config.Config{},
		dbHealthChecker: func(ctx context.Context) error {
			return context.DeadlineExceeded
		},
	}
	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503, got %d", w.Code)
	}
}

func TestReadyEndpoint_Ready(t *testing.T) {
	h := &APIHandler{
		cfg: &config.Config{},
		dbHealthChecker: func(ctx context.Context) error {
			return nil
		},
		listenerHealth: NewListenerHealth(time.Hour),
	}
	mux, _ := NewRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["status"] != "ready" {
		t.Errorf("expected status ready, got %s", resp["status"])
	}
}
