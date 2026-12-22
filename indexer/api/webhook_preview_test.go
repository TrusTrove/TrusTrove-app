package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleWebhookEventTypesPreview(t *testing.T) {
	h := readonlyTestHandler(t)
	h.cfg.RateLimitRPS = 1000
	r, stopRouter := NewRouter(h)
	t.Cleanup(stopRouter)

	req := httptest.NewRequest(http.MethodGet, "/webhooks/event-types", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /webhooks/event-types status = %d, want %d", rec.Code, http.StatusOK)
	}

	var body struct {
		EventTypes []struct {
			EventType      string          `json:"event_type"`
			SampleEnvelope json.RawMessage `json:"sample_envelope"`
		} `json:"event_types"`
		SignatureExample struct {
			HeaderName string `json:"header_name"`
			Signature  string `json:"sample_signature"`
		} `json:"signature_example"`
	}

	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if len(body.EventTypes) != 10 {
		t.Errorf("got %d event type previews, want 10", len(body.EventTypes))
	}

	if body.SignatureExample.HeaderName != "X-TrusTrove-Signature" {
		t.Errorf("signature header name = %q, want X-TrusTrove-Signature", body.SignatureExample.HeaderName)
	}

	foundCreated := false
	for _, et := range body.EventTypes {
		if et.EventType == "invoice.created" {
			foundCreated = true
			if len(et.SampleEnvelope) == 0 {
				t.Errorf("expected non-empty sample envelope")
			}
		}
	}
	if !foundCreated {
		t.Error("invoice.created preview missing from response")
	}
}
