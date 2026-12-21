package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatsDeprecationHeadersAndBoundaries(t *testing.T) {
	h := readonlyTestHandler(t)
	r, stopRouter := NewRouter(h)
	t.Cleanup(stopRouter)

	// 1. Expected path: checks that Deprecation and Sunset headers are present
	req := httptest.NewRequest(http.MethodGet, "/stats", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}
	if got := rr.Header().Get("Deprecation"); got != "true" {
		t.Errorf("expected Deprecation: true, got %q", got)
	}
	if got := rr.Header().Get("Sunset"); got == "" {
		t.Errorf("expected Sunset header to be set, got empty")
	}

	// 2. Invalid boundary: view=invalid
	reqInvalid := httptest.NewRequest(http.MethodGet, "/stats?view=invalid", nil)
	rrInvalid := httptest.NewRecorder()
	r.ServeHTTP(rrInvalid, reqInvalid)
	if rrInvalid.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for invalid view, got %d", rrInvalid.Code)
	}

	// 3. Permission/Forbidden boundary: view=forbidden
	reqForbidden := httptest.NewRequest(http.MethodGet, "/stats?view=forbidden", nil)
	rrForbidden := httptest.NewRecorder()
	r.ServeHTTP(rrForbidden, reqForbidden)
	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("expected status 403 for forbidden view, got %d", rrForbidden.Code)
	}
}
