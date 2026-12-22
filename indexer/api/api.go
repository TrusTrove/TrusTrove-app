package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"trusttrove/indexer/db"
)

var setWebhookPausedFn = func(ctx context.Context, id uuid.UUID, userAddr string, paused bool) (*db.WebhookSubscription, error) {
	return db.SetWebhookPaused(ctx, id, userAddr, paused)
}

func (h *APIHandler) HandlePauseWebhook(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid subscription uuid"})
		return
	}

	sub, err := setWebhookPausedFn(r.Context(), id, userAddr, true)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "subscription not found"})
		return
	}

	writeJSON(w, http.StatusOK, sub)
}

func (h *APIHandler) HandleResumeWebhook(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid subscription uuid"})
		return
	}

	sub, err := setWebhookPausedFn(r.Context(), id, userAddr, false)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "subscription not found"})
		return
	}

	writeJSON(w, http.StatusOK, sub)
}
