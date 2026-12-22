package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestIDAndPanicRecoveryMiddleware(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Request-ID") == "" {
			t.Fatal("expected X-Request-ID header")
		}
		panic("oops")
	})

	chain := RequestIDMiddleware(PanicRecoveryMiddleware(handler))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("X-Request-ID", "test-req-123")
	rec := httptest.NewRecorder()

	chain.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", rec.Code)
	}

	if rec.Header().Get("X-Request-ID") != "test-req-123" {
		t.Errorf("expected X-Request-ID header to be preserved, got %s", rec.Header().Get("X-Request-ID"))
	}

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode error JSON: %v", err)
	}

	if body["request_id"] != "test-req-123" {
		t.Errorf("expected request_id in json to be test-req-123, got %v", body["request_id"])
	}
	if body["error"] != "internal server error" {
		t.Errorf("expected error message, got %v", body["error"])
	}
}
