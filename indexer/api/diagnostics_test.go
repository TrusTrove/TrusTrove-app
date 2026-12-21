package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"trusttrove/indexer/config"
)

func TestHandleDiagnostics_ForbiddenWithoutKey(t *testing.T) {
	h, err := NewAPIHandler(&config.Config{
		OperatorKey: "secret-operator-key",
	})
	if err != nil {
		t.Fatalf("failed to create API handler: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/diagnostics", nil)
	rec := httptest.NewRecorder()

	h.HandleDiagnostics(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("want status 403, got %d", rec.Code)
	}
}

func TestHandleDiagnostics_SuccessWithKey(t *testing.T) {
	h, err := NewAPIHandler(&config.Config{
		OperatorKey: "secret-operator-key",
	})
	if err != nil {
		t.Fatalf("failed to create API handler: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/diagnostics", nil)
	rereq := req.WithContext(req.Context())
	req.Header.Set("X-Operator-Key", "secret-operator-key")
	rec := httptest.NewRecorder()

	h.HandleDiagnostics(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("want status 200, got %d", rec.Code)
	}

	var resp DiagnosticsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode diagnostics response: %v", err)
	}

	if resp.Database != StatusUnhealthy && resp.Database != StatusHealthy {
		t.Errorf("unexpected database status: %q", resp.Database)
	}
}
