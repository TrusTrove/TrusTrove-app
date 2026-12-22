package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"
)

// openAPIOperations parses an OpenAPI document and returns every documented
// "METHOD /path" operation. It errors on a document with no paths so an empty
// or truncated spec cannot silently pass the compatibility check.
func openAPIOperations(raw []byte) ([]string, error) {
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Paths) == 0 {
		return nil, os.ErrInvalid
	}
	methods := map[string]bool{"get": true, "post": true, "put": true, "patch": true, "delete": true}
	var ops []string
	for path, item := range doc.Paths {
		for key := range item {
			if methods[strings.ToLower(key)] {
				ops = append(ops, strings.ToUpper(key)+" "+path)
			}
		}
	}
	sort.Strings(ops)
	return ops, nil
}

func loadIndexerSpec(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi", "indexer.yaml"))
	if err != nil {
		t.Fatalf("read OpenAPI spec: %v", err)
	}
	return raw
}

// TestOpenAPISchemaCompatibilityCheck fails when an operation documented in
// docs/openapi/indexer.yaml is no longer served by the router, which is a
// breaking removal for API consumers.
func TestOpenAPISchemaCompatibilityCheck(t *testing.T) {
	documented, err := openAPIOperations(loadIndexerSpec(t))
	if err != nil {
		t.Fatalf("parse OpenAPI spec: %v", err)
	}

	r, stopRouter := NewRouter(readonlyTestHandler(t))
	t.Cleanup(stopRouter)

	served := map[string]bool{}
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		served[method+" "+strings.TrimSuffix(route, "/")] = true
		return nil
	}); err != nil {
		t.Fatalf("walk router: %v", err)
	}

	for _, op := range documented {
		if !served[op] {
			t.Errorf("documented operation %q is not served by the router (breaking removal or spec drift)", op)
		}
	}
}

func TestOpenAPIOperations_Boundaries(t *testing.T) {
	if _, err := openAPIOperations([]byte("openapi: 3.0.0\npaths: {}\n")); err == nil {
		t.Error("expected an error for a spec with no paths")
	}
	if _, err := openAPIOperations([]byte("paths: [unterminated")); err == nil {
		t.Error("expected an error for malformed YAML")
	}
	ops, err := openAPIOperations([]byte("paths:\n  /x:\n    parameters: []\n    get: {}\n    POST: {}\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := strings.Join(ops, ","); got != "GET /x,POST /x" {
		t.Errorf("operations = %q, want %q", got, "GET /x,POST /x")
	}
}

// TestOpenAPIPermissionBoundary checks a documented protected operation still
// rejects unauthenticated callers.
func TestOpenAPIPermissionBoundary(t *testing.T) {
	r, stopRouter := NewRouter(readonlyTestHandler(t))
	t.Cleanup(stopRouter)

	req := httptest.NewRequest(http.MethodPost, "/invoices", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("POST /invoices without auth status = %d, want 401", rec.Code)
	}
}
