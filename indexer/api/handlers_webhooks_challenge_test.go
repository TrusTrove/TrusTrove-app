package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestHandleVerifyAndChallengeWebhook(t *testing.T) {
	h := newTestHandler(t)
	id := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	origVerify := verifyWebhookChallengeFn
	origRetrigger := retriggerWebhookChallengeFn
	defer func() {
		verifyWebhookChallengeFn = origVerify
		retriggerWebhookChallengeFn = origRetrigger
	}()

	verifyWebhookChallengeFn = func(ctx context.Context, gotID uuid.UUID, userAddr, token string) (*WebhookSubscription, error) {
		if gotID != id || userAddr != "GADDR..." || token != "secret-token" {
			return nil, httpErrorf(http.StatusBadRequest, "invalid")
		}
		return &WebhookSubscription{
			ID:          id,
			UserAddress: userAddr,
			URL:         "https://example.com/webhook",
			Active:      true,
			EventTypes:  []string{"all"},
			CreatedAt:   time.Now(),
		}, nil
	}

	retriggerWebhookChallengeFn = func(ctx context.Context, gotID uuid.UUID, userAddr string) error {
		if gotID != id || userAddr != "GADDR..." {
			return httpErrorf(http.StatusNotFound, "not found")
		}
		return nil
	}

	// Test re-verify endpoint
	req := httptest.NewRequest(http.MethodPost, "/webhooks/"+id.String()+"/verify", bytes.NewBufferString(`{"token":"secret-token"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(WithUserAddress(req.Context(), "GADDR..."))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	h.HandleVerifyWebhookChallenge(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("verify failed: got %d, want 200 (body %s)", w.Code, w.Body.String())
	}

	// Test re-trigger challenge endpoint
	req2 := httptest.NewRequest(http.MethodPost, "/webhooks/"+id.String()+"/challenge", nil)
	req2 = req2.WithContext(WithUserAddress(req2.Context(), "GADDR..."))
	rctx2 := chi.NewRouteContext()
	rctx2.URLParams.Add("id", id.String())
	req2 = req2.WithContext(context.WithValue(req2.Context(), chi.RouteCtxKey, rctx2))

	w2 := httptest.NewRecorder()
	h.HandleTriggerWebhookChallenge(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("challenge trigger failed: got %d, want 200 (body %s)", w2.Code, w2.Body.String())
	}
}
