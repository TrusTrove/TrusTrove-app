package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"trusttrove/indexer/db"
)

func TestHandlePauseWebhook_Unauthorized(t *testing.T) {
	h := &APIHandler{}
	req := httptest.NewRequest(http.MethodPatch, "/webhooks/123e4567-e89b-12d3-a456-426614174000", nil)
	w := httptest.NewRecorder()

	h.HandlePauseWebhook(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

func TestHandlePauseWebhook_InvalidUUID(t *testing.T) {
	h := &APIHandler{}
	req := httptest.NewRequest(http.MethodPatch, "/webhooks/not-a-uuid", nil)
	ctx := context.WithValue(req.Context(), userAddressKey, "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.HandlePauseWebhook(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
}

func TestHandlePauseWebhook_Success(t *testing.T) {
	oldFn := setWebhookPausedFn
	defer func() { setWebhookPausedFn = oldFn }()

	subID := uuid.New()
	setWebhookPausedFn = func(ctx context.Context, id uuid.UUID, userAddr string, paused bool) (*db.WebhookSubscription, error) {
		return &db.WebhookSubscription{
			ID:          subID,
			UserAddress: userAddr,
			TargetURL:   "https://example.com/hook",
			Paused:      paused,
		}, nil
	}

	h := &APIHandler{}
	req := httptest.NewRequest(http.MethodPatch, "/webhooks/"+subID.String(), nil)
	ctx := context.WithValue(req.Context(), userAddressKey, "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.HandlePauseWebhook(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}

func TestHandleResumeWebhook_Success(t *testing.T) {
	oldFn := setWebhookPausedFn
	defer func() { setWebhookPausedFn = oldFn }()

	subID := uuid.New()
	setWebhookPausedFn = func(ctx context.Context, id uuid.UUID, userAddr string, paused bool) (*db.WebhookSubscription, error) {
		return &db.WebhookSubscription{
			ID:          subID,
			UserAddress: userAddr,
			TargetURL:   "https://example.com/hook",
			Paused:      paused,
		}, nil
	}

	h := &APIHandler{}
	req := httptest.NewRequest(http.MethodPatch, "/webhooks/"+subID.String(), nil)
	ctx := context.WithValue(req.Context(), userAddressKey, "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.HandleResumeWebhook(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}
