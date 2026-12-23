package api

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"trusttrove/indexer/db"
)

const (
	webhookChallengeTimeout   = 5 * time.Second
	maxWebhookChallengeReply  = 4 << 10
	webhookVerificationType   = "webhook.verification"
	errWebhookChallengeFailed = "destination did not answer the ownership challenge"
)

// webhookChallengeURLGuard is the SSRF guard for the challenge request. It is a
// variable so tests can point it at a local test server.
var webhookChallengeURLGuard = isSafeURL

// markWebhookVerified is isolated in a variable so tests can run without a
// database.
var markWebhookVerified = func(ctx context.Context, id uuid.UUID, userAddr string) (bool, error) {
	return db.MarkWebhookSubscriptionVerified(ctx, id, userAddr)
}

// sendWebhookChallenge POSTs the ownership challenge to the destination and
// returns nil only when it answers 2xx with a JSON body that echoes the token.
// The destination is re-checked against the SSRF guard and redirects are not
// followed, so the token cannot be forwarded to a third party.
var sendWebhookChallenge = func(ctx context.Context, sub *db.WebhookSubscription) error {
	if !webhookChallengeURLGuard(sub.TargetURL) {
		return errors.New("destination url is not allowed")
	}
	body, err := json.Marshal(map[string]string{
		"type":            webhookVerificationType,
		"subscription_id": sub.ID.String(),
		"challenge":       sub.ChallengeToken,
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, webhookChallengeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.TargetURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Timeout: webhookChallengeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("destination answered status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxWebhookChallengeReply))
	if err != nil {
		return err
	}
	var reply struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return errors.New("destination reply is not the expected JSON")
	}
	if subtle.ConstantTimeCompare([]byte(reply.Challenge), []byte(sub.ChallengeToken)) != 1 {
		return errors.New("destination echoed the wrong challenge")
	}
	return nil
}

// HandleVerifyWebhook proves the caller controls the destination
// (POST /webhooks/{id}/verify). The server sends a random challenge token to
// the destination URL and marks the subscription verified only when the
// destination echoes it back. The token is never returned to the caller, so
// owning the API account alone is not enough.
func (h *APIHandler) HandleVerifyWebhook(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	sub, found, err := getWebhookSubByOwner(r.Context(), id, userAddr)
	if err != nil {
		internalError(w, r, "failed to load webhook subscription", err)
		return
	}
	if !found || sub == nil {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}
	if sub.VerifiedAt != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"id": sub.ID, "verified": true})
		return
	}
	if err := sendWebhookChallenge(r.Context(), sub); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]interface{}{
			"id":       sub.ID,
			"verified": false,
			"error":    errWebhookChallengeFailed,
			"detail":   err.Error(),
		})
		return
	}
	updated, err := markWebhookVerified(r.Context(), id, userAddr)
	if err != nil {
		internalError(w, r, "failed to record webhook verification", err)
		return
	}
	if !updated {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}
	if db.Pool != nil {
		_ = db.CreateWebhookAuditLog(r.Context(), db.Pool, sub.ID, userAddr, "webhook.verified")
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"id": sub.ID, "verified": true})
}
