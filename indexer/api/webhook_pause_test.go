package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const pauseTestAddr = "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"

func pauseRequest(h http.HandlerFunc, id string, addr string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/"+id+"/pause", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	if addr != "" {
		ctx = WithUserAddress(ctx, addr)
	}
	w := httptest.NewRecorder()
	h(w, req.WithContext(ctx))
	return w
}

func stubSetWebhookPaused(t *testing.T, fn func(ctx context.Context, id uuid.UUID, userAddr string, paused bool) (*WebhookPauseState, error)) {
	t.Helper()
	orig := setWebhookPaused
	setWebhookPaused = fn
	t.Cleanup(func() { setWebhookPaused = orig })
}

func TestHandlePauseWebhook_Unauthorized(t *testing.T) {
	h := &APIHandler{}
	w := pauseRequest(h.HandlePauseWebhook, uuid.NewString(), "")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestHandlePauseWebhook_InvalidID(t *testing.T) {
	h := &APIHandler{}
	w := pauseRequest(h.HandlePauseWebhook, "not-a-uuid", pauseTestAddr)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestHandlePauseAndResumeWebhook_Success(t *testing.T) {
	id := uuid.New()
	var gotPaused bool
	var gotAddr string
	stubSetWebhookPaused(t, func(_ context.Context, sid uuid.UUID, userAddr string, paused bool) (*WebhookPauseState, error) {
		gotPaused, gotAddr = paused, userAddr
		return &WebhookPauseState{ID: sid, URL: "https://example.com/hook", Paused: paused}, nil
	})
	h := &APIHandler{}

	if w := pauseRequest(h.HandlePauseWebhook, id.String(), pauseTestAddr); w.Code != http.StatusOK || !gotPaused || gotAddr != pauseTestAddr {
		t.Errorf("pause: status=%d paused=%v addr=%q", w.Code, gotPaused, gotAddr)
	}
	if w := pauseRequest(h.HandleResumeWebhook, id.String(), pauseTestAddr); w.Code != http.StatusOK || gotPaused {
		t.Errorf("resume: status=%d paused=%v", w.Code, gotPaused)
	}
}

func TestHandlePauseWebhook_NotOwnerIsNotFound(t *testing.T) {
	stubSetWebhookPaused(t, func(context.Context, uuid.UUID, string, bool) (*WebhookPauseState, error) {
		return nil, nil
	})
	h := &APIHandler{}
	w := pauseRequest(h.HandlePauseWebhook, uuid.NewString(), pauseTestAddr)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}
