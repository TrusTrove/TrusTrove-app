package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestHandleRotateWebhookSecret(t *testing.T) {
	h := newTestHandler(t)
	orig := rotateWebhookSecretFn
	defer func() { rotateWebhookSecretFn = orig }()

	id := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	expires := time.Now().Add(24 * time.Hour)
	rotateWebhookSecretFn = func(_ context.Context, gotID uuid.UUID, userAddr, newSecret string, overlap time.Duration) (*db.WebhookSubscription, error) {
		if gotID != id || userAddr != "GADDR..." || newSecret == "" || overlap != defaultWebhookSecretOverlap {
			t.Fatalf("unexpected args")
		}
		return &db.WebhookSubscription{ID: id, TargetURL: "https://example.com", EventTypes: []string{"all"}, Active: true, UpdatedAt: time.Now(), PreviousSecretExpires: &expires}, nil
	}

	req := httptest.NewRequest(http.MethodPost, "/webhooks/"+id.String()+"/rotate-secret", bytes.NewBufferString("{}"))
	req = req.WithContext(WithUserAddress(req.Context(), "GADDR..."))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleRotateWebhookSecret(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "signing_secret") || !strings.Contains(body, "previous_secret_expires_at") {
		t.Fatalf("missing fields: %s", body)
	}

	// not found / permission boundary
	rotateWebhookSecretFn = func(_ context.Context, _ uuid.UUID, _ string, _ string, _ time.Duration) (*db.WebhookSubscription, error) {
		return nil, nil
	}
	req2 := httptest.NewRequest(http.MethodPost, "/webhooks/"+id.String()+"/rotate-secret", nil)
	req2 = req2.WithContext(WithUserAddress(req2.Context(), "GADDR..."))
	rctx2 := chi.NewRouteContext()
	rctx2.URLParams.Add("id", id.String())
	req2 = req2.WithContext(context.WithValue(req2.Context(), chi.RouteCtxKey, rctx2))
	w2 := httptest.NewRecorder()
	h.HandleRotateWebhookSecret(w2, req2)
	if w2.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d", w2.Code)
	}
}
