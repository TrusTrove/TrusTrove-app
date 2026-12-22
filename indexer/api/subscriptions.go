package api

import (
	"net/http"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)


func (h *APIHandler) HandleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	userAddress, ok := GetUserAddress(r.Context())
	if !ok || userAddress == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	var req createWebhookRequest
	if !decodeJSONBody(w, r, &req, 1024) {
		return
	}
	if req.URL == "" {
		http.Error(w, "url is required", http.StatusBadRequest)
		return
	}

	secret := uuid.New().String()
	sub, err := db.CreateWebhookSubscription(r.Context(), h.db, userAddress, req.URL, secret, req.OrderedDelivery)
	if err != nil {
		internalError(w, r, "failed to create webhook subscription", err)
		return
	}

	writeJSON(w, http.StatusCreated, sub)
}
type createWebhookRequest struct {
	URL             string `json:"url"`
	OrderedDelivery bool   `json:"ordered_delivery"`
}

// HandleCreateWebhook is defined in handlers_webhooks.go

func (h *APIHandler) HandleGetWebhooks(w http.ResponseWriter, r *http.Request) {
	userAddress, ok := GetUserAddress(r.Context())
	if !ok || userAddress == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	subs, err := db.GetWebhookSubscriptionsByUser(r.Context(), h.db, userAddress)
	if err != nil {
		internalError(w, r, "failed to retrieve webhook subscriptions", err)
		return
	}
	if subs == nil {
		subs = []db.WebhookSubscription{}
	}

	writeJSON(w, http.StatusOK, subs)
}

func (h *APIHandler) HandleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	userAddress, ok := GetUserAddress(r.Context())
	if !ok || userAddress == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	sID := chi.URLParam(r, "id")
	id, err := uuid.Parse(sID)
	if err != nil {
		http.Error(w, "invalid webhook subscription id", http.StatusBadRequest)
		return
	}

	deleted, err := db.DeleteWebhookSubscription(r.Context(), h.db, id, userAddress)
	if err != nil {
		internalError(w, r, "failed to delete webhook subscription", err)
		return
	}
	if !deleted {
		http.Error(w, "webhook subscription not found or unauthorized", http.StatusNotFound)
		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
