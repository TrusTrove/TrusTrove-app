package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// errorStack mirrors the order used by NewRouter for the pieces under test.
func errorStack(h http.HandlerFunc) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(AccessLogMiddleware())
	r.Use(ErrorRequestIDMiddleware())
	r.Use(RecoveryMiddleware())
	r.Get("/x", h)
	r.Head("/x", h)
	return r
}

func serve(h http.Handler, method string, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/x", nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestErrorResponsesCarryTheRequestID(t *testing.T) {
	t.Run("JSON error body gains request_id matching the header", func(t *testing.T) {
		h := errorStack(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"bad input"}`))
		})
		rec := serve(h, http.MethodGet, "")
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("body is not JSON: %v (%s)", err, rec.Body.String())
		}
		id := rec.Header().Get("X-Request-Id")
		if rec.Code != 400 || id == "" || body["request_id"] != id || body["error"] != "bad input" {
			t.Fatalf("code=%d header=%q body=%v", rec.Code, id, body)
		}
	})

	t.Run("existing request_id is preserved", func(t *testing.T) {
		h := errorStack(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"x","request_id":"already-set"}`))
		})
		if body := serve(h, http.MethodGet, "").Body.String(); !strings.Contains(body, `"already-set"`) {
			t.Fatalf("request id overwritten: %s", body)
		}
	})

	t.Run("panic recovery keeps the id in header and body", func(t *testing.T) {
		h := errorStack(func(http.ResponseWriter, *http.Request) { panic("boom") })
		rec := serve(h, http.MethodGet, "")
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		id := rec.Header().Get("X-Request-Id")
		if rec.Code != 500 || id == "" || body["request_id"] != id {
			t.Fatalf("code=%d header=%q body=%s", rec.Code, id, rec.Body.String())
		}
	})

	t.Run("plain text error stays text without a JSON Accept header", func(t *testing.T) {
		h := errorStack(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", http.StatusForbidden) })
		rec := serve(h, http.MethodGet, "")
		if rec.Body.String() != "nope\n" || rec.Header().Get("X-Request-Id") == "" {
			t.Fatalf("body=%q header=%q", rec.Body.String(), rec.Header().Get("X-Request-Id"))
		}
	})

	t.Run("plain text error becomes the envelope for JSON clients", func(t *testing.T) {
		h := errorStack(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", http.StatusForbidden) })
		rec := serve(h, http.MethodGet, "application/json")
		var env ErrorEnvelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("not JSON: %v (%s)", err, rec.Body.String())
		}
		if env.Message != "nope" || env.Code != "FORBIDDEN" || env.RequestID != rec.Header().Get("X-Request-Id") || env.RequestID == "" {
			t.Fatalf("envelope=%+v header=%q", env, rec.Header().Get("X-Request-Id"))
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Fatalf("content-type=%q", ct)
		}
	})

	t.Run("empty error body gets the envelope for JSON clients", func(t *testing.T) {
		h := errorStack(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
		var env ErrorEnvelope
		_ = json.Unmarshal(serve(h, http.MethodGet, "application/json").Body.Bytes(), &env)
		if env.Message != "Not Found" || env.RequestID == "" {
			t.Fatalf("envelope=%+v", env)
		}
	})

	t.Run("success responses are untouched", func(t *testing.T) {
		h := errorStack(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		})
		if body := serve(h, http.MethodGet, "").Body.String(); body != `{"ok":true}` {
			t.Fatalf("body=%s", body)
		}
	})

	t.Run("HEAD errors keep headers and an empty body", func(t *testing.T) {
		h := errorStack(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
		rec := serve(h, http.MethodHead, "application/json")
		if rec.Code != 404 || rec.Body.Len() != 0 || rec.Header().Get("X-Request-Id") == "" {
			t.Fatalf("code=%d body=%q", rec.Code, rec.Body.String())
		}
	})
}
