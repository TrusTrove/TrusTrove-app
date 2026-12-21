package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpenAPISchemaCompatibilityCheck verifies that documented API endpoints
// return responses compatible with the expected schema fields without breaking removals.
func TestOpenAPISchemaCompatibilityCheck(t *testing.T) {
	specPath := filepath.Join("..", "..", "docs", "openapi", "indexer.yaml")
	if _, err := os.Stat(specPath); err != nil {
		specPath = filepath.Join("docs", "openapi", "indexer.yaml")
	}
	if _, err := os.Stat(specPath); err != nil {
		specPath = filepath.Join("..", "docs", "openapi", "indexer.yaml")
	}
	if _, err := os.Stat(specPath); err != nil {
		t.Fatalf("openapi spec not found: %v", err)
	}

	h := readonlyTestHandler(t)
	r, stopRouter := NewRouter(h)
	t.Cleanup(stopRouter)

	t.Run("GET /health expected path", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
			t.Errorf("GET /health status = %d, want 200 or 503", rec.Code)
		}

		var body map[string]interface{}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to decode /health json response: %v", err)
		}

		if _, ok := body["status"]; !ok {
			t.Error("GET /health response missing required 'status' field defined in OpenAPI schema")
		}
	})

	t.Run("GET /stats expected path", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/stats", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("GET /stats status = %d, want 200", rec.Code)
		}

		var body map[string]interface{}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to decode /stats json response: %v", err)
		}

		requiredFields := []string{"total_invoices", "total_volume", "total_funded", "active_pools"}
		for _, f := range requiredFields {
			if _, ok := body[f]; !ok {
				t.Errorf("GET /stats response missing expected schema field %q", f)
			}
		}
	})

	t.Run("GET /invoices empty or invalid boundary", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/invoices?limit=-1", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest {
			t.Errorf("GET /invoices with invalid limit status = %d, want 200 or 400", rec.Code)
		}
	})

	t.Run("POST /invoices permission boundary without auth", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/invoices", strings.NewReader(`{}`)) 
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("POST /invoices without auth status = %d, want 401 Unauthorized", rec.Code)
		}
	})
}
