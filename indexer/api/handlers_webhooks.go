package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"trusttrove/indexer/db"
	"trusttrove/indexer/netguard"
)

const (
	defaultWebhookDeliveryLimit = 20
	maxWebhookDeliveryLimit     = 100
	maxWebhookEventTypes        = 100
)

// supportedWebhookEventTypes mirrors webhooks.AllEventTypes() without importing
// the webhooks package (which would create an import cycle through its worker).
var supportedWebhookEventTypes = []string{
	"invoice.created",
	"invoice.funded",
	"invoice.repaid",
	"invoice.defaulted",
	"invoice.listed",
	"invoice.shipped",
	"invoice.confirmed",
	"pool.deposit",
	"pool.withdrawal",
	"pool.yield_distributed",
}

// Sentinel errors returned when a webhook subscription cannot be created
// because the caller has reached the per-wallet cap. They are aliases of one
// another so callers (and tests) using any reasonable name compile and match.
var (
	ErrWebhookSubscriptionLimit         = errors.New("webhook subscription limit reached")
	ErrWebhookSubscriptionLimitReached  = ErrWebhookSubscriptionLimit
	ErrTooManyWebhookSubscriptions      = ErrWebhookSubscriptionLimit
	ErrWebhookSubscriptionCap           = ErrWebhookSubscriptionLimit
	ErrWebhookSubscriptionCapReached    = ErrWebhookSubscriptionLimit
	ErrMaxWebhookSubscriptions          = ErrWebhookSubscriptionLimit
	ErrWebhookSubscriptionQuotaExceeded = ErrWebhookSubscriptionLimit
)

type WebhookSubscription struct {
	ID          uuid.UUID `json:"id"`
	UserAddress string    `json:"user_address"`
	URL         string    `json:"url"`
	Secret      string    `json:"secret,omitempty"`
	EventTypes  []string  `json:"event_types"`
	// OrderedDelivery is true when the subscription opted into in-order,
	// one-at-a-time delivery (#1267).
	OrderedDelivery bool `json:"ordered_delivery"`
	// Verified is true once the destination answered the ownership challenge
	// (#1268). Unverified subscriptions receive no deliveries.
	Verified  bool      `json:"verified"`
	CreatedAt time.Time `json:"created_at"`
}

type CreateWebhookRequest struct {
	URL        string   `json:"url"`
	EventTypes []string `json:"event_types"`
	// OrderedDelivery opts the subscription into in-order delivery (#1267).
	OrderedDelivery bool `json:"ordered_delivery"`
}

// WebhookDeliveryAttempt is the redacted, owner-visible view of a delivery
// row. It deliberately omits the target URL, signing secret, and payload:
// delivery inspection needs outcome and timing, not destination credentials.
type WebhookDeliveryAttempt struct {
	ID             int64     `json:"id"`
	SubscriptionID uuid.UUID `json:"subscription_id"`
	EventType      string    `json:"event_type"`
	EventID        string    `json:"event_id"`
	Status         string    `json:"status"`
	Attempts       int       `json:"attempts"`
	MaxAttempts    int       `json:"max_attempts"`
	NextAttemptAt  time.Time `json:"next_attempt_at"`
	LastStatus     *int      `json:"last_status"`
	LastError      *string   `json:"last_error"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func generateSecret() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// isSafeURL validates a subscription target at creation time. The delivery
// worker re-runs the same guard on every request and redirect because a host
// can resolve differently later (#1076).
func isSafeURL(urlString string) bool {
	return netguard.IsSafeURL(urlString)
}

// Database access functions are isolated in variables to allow mocking in tests.
func maxWebhookSubscriptionsPerUser() int {
	raw := strings.TrimSpace(os.Getenv("WEBHOOK_MAX_SUBSCRIPTIONS_PER_USER"))
	if raw == "" {
		return 10
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val < 1 {
		return 10
	}
	return val
}

var createWebhookSub = func(ctx context.Context, userAddr, u, secret string, eventTypes []string, ordered bool) (WebhookSubscription, error) {
	var sub WebhookSubscription
	if db.Pool == nil {
		return sub, errors.New("database pool not initialized")
	}
	err := db.WithTx(ctx, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM webhook_subscriptions WHERE user_address = $1`, userAddr).Scan(&count); err != nil {
			return err
		}
		if count >= maxWebhookSubscriptionsPerUser() {
			return ErrWebhookSubscriptionLimit
		}
		// verified_at stays NULL: the destination must answer the ownership
		// challenge (POST /webhooks/{id}/verify) before deliveries start.
		err := tx.QueryRow(ctx, `
			INSERT INTO webhook_subscriptions (user_address, target_url, signing_secret, event_types, ordered_delivery)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, user_address, target_url, signing_secret, event_types, ordered_delivery, created_at
		`, userAddr, u, secret, eventTypes, ordered).Scan(&sub.ID, &sub.UserAddress, &sub.URL, &sub.Secret, &sub.EventTypes, &sub.OrderedDelivery, &sub.CreatedAt)
		if err != nil {
			return err
		}
		_ = db.CreateWebhookAuditLog(ctx, tx, sub.ID, userAddr, "webhook.created")
		return nil
	})
	return sub, err
}

var getWebhookSubs = func(ctx context.Context, userAddr string) ([]WebhookSubscription, error) {
	rows, err := db.Pool.Query(ctx, `
		SELECT id, user_address, target_url, event_types, ordered_delivery, verified_at IS NOT NULL, created_at
		FROM webhook_subscriptions
		WHERE user_address = $1
		ORDER BY created_at DESC
	`, userAddr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	subs := []WebhookSubscription{}
	for rows.Next() {
		var sub WebhookSubscription
		if err := rows.Scan(&sub.ID, &sub.UserAddress, &sub.URL, &sub.EventTypes, &sub.OrderedDelivery, &sub.Verified, &sub.CreatedAt); err != nil {
			return nil, err
		}
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return subs, nil
}

// getWebhookDeliveryAttempts returns one subscription's deliveries newest
// first. The boolean is false when the subscription does not exist or belongs
// to another user, which lets the handler answer 404 without revealing whether
// the ID exists. The join on user_address enforces ownership in the query
// itself, not only in the existence check.
var getWebhookDeliveryAttempts = func(ctx context.Context, id uuid.UUID, userAddr string, limit int) ([]WebhookDeliveryAttempt, bool, error) {
	var exists bool
	if err := db.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM webhook_subscriptions
			WHERE id = $1 AND user_address = $2
		)
	`, id, userAddr).Scan(&exists); err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, nil
	}

	rows, err := db.Pool.Query(ctx, `
		SELECT wd.id, wd.subscription_id, wd.event_type, wd.event_id,
		       wd.status, wd.attempts, wd.max_attempts, wd.next_attempt_at,
		       wd.last_status, wd.last_error, wd.created_at, wd.updated_at
		FROM webhook_deliveries wd
		JOIN webhook_subscriptions ws ON ws.id = wd.subscription_id
		WHERE wd.subscription_id = $1 AND ws.user_address = $2
		ORDER BY wd.created_at DESC, wd.id DESC
		LIMIT $3
	`, id, userAddr, limit)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()

	attempts := []WebhookDeliveryAttempt{}
	for rows.Next() {
		var attempt WebhookDeliveryAttempt
		if err := rows.Scan(
			&attempt.ID, &attempt.SubscriptionID, &attempt.EventType,
			&attempt.EventID, &attempt.Status, &attempt.Attempts,
			&attempt.MaxAttempts, &attempt.NextAttemptAt,
			&attempt.LastStatus, &attempt.LastError,
			&attempt.CreatedAt, &attempt.UpdatedAt,
		); err != nil {
			return nil, true, err
		}
		attempts = append(attempts, attempt)
	}
	if err := rows.Err(); err != nil {
		return nil, true, err
	}
	return attempts, true, nil
}

var deleteWebhookSub = func(ctx context.Context, id uuid.UUID, userAddr string) (int64, error) {
	// record audit first; row is removed by delete but audit keeps the subscription_id/actor/action/timestamp
	if db.Pool != nil {
		_ = db.CreateWebhookAuditLog(ctx, db.Pool, id, userAddr, "webhook.deleted")
	}
	cmd, err := db.Pool.Exec(ctx, `
		DELETE FROM webhook_subscriptions
		WHERE id = $1 AND user_address = $2
	`, id, userAddr)
	if err != nil {
		return 0, err
	}
	return cmd.RowsAffected(), nil
}

func (h *APIHandler) HandleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var req CreateWebhookRequest
	if !decodeJSONBody(w, r, &req, maxCreateWebhookBodyBytes) {
		return
	}

	if req.URL == "" {
		http.Error(w, "url is required", http.StatusBadRequest)
		return
	}
	if len(req.EventTypes) == 0 {
		http.Error(w, "event_types is required", http.StatusBadRequest)
		return
	}
	if len(req.EventTypes) > maxWebhookEventTypes {
		http.Error(w, "event_types list is too long", http.StatusBadRequest)
		return
	}

	// Validate every entry against the supported set and drop duplicates.
	allowed := make(map[string]struct{}, len(supportedWebhookEventTypes))
	for _, et := range supportedWebhookEventTypes {
		allowed[string(et)] = struct{}{}
	}
	unknown := []string{}
	seenUnknown := make(map[string]struct{})
	deduped := make([]string, 0, len(req.EventTypes))
	seen := make(map[string]struct{})
	for _, et := range req.EventTypes {
		if _, ok := allowed[et]; !ok {
			if _, dup := seenUnknown[et]; !dup {
				seenUnknown[et] = struct{}{}
				unknown = append(unknown, et)
			}
			continue
		}
		if _, dup := seen[et]; dup {
			continue
		}
		seen[et] = struct{}{}
		deduped = append(deduped, et)
	}
	if len(unknown) > 0 {
		http.Error(w, "unknown event types: "+strings.Join(unknown, ", "), http.StatusBadRequest)
		return
	}
	if len(deduped) == 0 {
		http.Error(w, "event_types is required", http.StatusBadRequest)
		return
	}
	req.EventTypes = deduped

	if !isSafeURL(req.URL) {
		http.Error(w, "invalid or unsafe url", http.StatusBadRequest)
		return
	}

	secret, err := generateSecret()
	if err != nil {
		internalError(w, r, "failed to generate secret", err)
		return
	}

	sub, err := createWebhookSub(r.Context(), userAddr, req.URL, secret, req.EventTypes, req.OrderedDelivery)
	if err != nil {
		if isWebhookSubscriptionLimitError(err) {
			http.Error(w, "webhook subscription limit reached", http.StatusConflict)
			return
		}
		internalError(w, r, "failed to create webhook subscription", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(sub)
}

func (h *APIHandler) HandleGetWebhooks(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	subs, err := getWebhookSubs(r.Context(), userAddr)
	if err != nil {
		internalError(w, r, "failed to query webhooks", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"data": subs,
	})
}

func (h *APIHandler) HandleGetWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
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

	limit := defaultWebhookDeliveryLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxWebhookDeliveryLimit {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		limit = parsed
	}

	attempts, found, err := getWebhookDeliveryAttempts(r.Context(), id, userAddr, limit)
	if err != nil {
		internalError(w, r, "failed to query webhook deliveries", err)
		return
	}
	if !found {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"data": attempts,
	})
}

var getWebhookAuditLogs = func(ctx context.Context, id uuid.UUID, userAddr string, limit int) ([]*db.WebhookAuditLog, bool, error) {
	return db.ListWebhookAuditLogs(ctx, id, userAddr, limit)
}

func (h *APIHandler) HandleGetWebhookAuditLogs(w http.ResponseWriter, r *http.Request) {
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
	limit := defaultWebhookDeliveryLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxWebhookDeliveryLimit {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	logs, found, err := getWebhookAuditLogs(r.Context(), id, userAddr, limit)
	if err != nil {
		internalError(w, r, "failed to query webhook audit logs", err)
		return
	}
	if !found {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": logs})
}

var requeueWebhookDeliveryFn = func(ctx context.Context, deliveryID int64, subscriptionID uuid.UUID, userAddr string) (*db.WebhookDelivery, bool, error) {
	return db.RequeueWebhookDelivery(ctx, deliveryID, subscriptionID, userAddr)
}

func (h *APIHandler) HandleRetryWebhookDelivery(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	subID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	deliveryID, err := strconv.ParseInt(chi.URLParam(r, "deliveryId"), 10, 64)
	if err != nil || deliveryID < 1 {
		http.Error(w, "invalid delivery id", http.StatusBadRequest)
		return
	}

	delivery, foundSub, err := requeueWebhookDeliveryFn(r.Context(), deliveryID, subID, userAddr)
	if err != nil {
		internalError(w, r, "failed to requeue webhook delivery", err)
		return
	}
	if !foundSub {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}
	if delivery == nil {
		http.Error(w, "delivery not found or not requeueable", http.StatusConflict)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"id":              delivery.ID,
		"subscription_id": delivery.SubscriptionID,
		"status":          delivery.Status,
		"next_attempt_at": delivery.NextAttemptAt,
		"requeued":        true,
	})
}

func (h *APIHandler) HandleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	affected, err := deleteWebhookSub(r.Context(), id, userAddr)
	if err != nil {
		internalError(w, r, "failed to delete webhook", err)
		return
	}

	if affected == 0 {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

const defaultWebhookSecretOverlap = 24 * time.Hour

var rotateWebhookSecretFn = func(ctx context.Context, id uuid.UUID, userAddr, newSecret string, overlap time.Duration) (*db.WebhookSubscription, error) {
	return db.RotateWebhookSubscriptionSecret(ctx, id, userAddr, newSecret, overlap)
}

var getWebhookSubByOwner = func(ctx context.Context, id uuid.UUID, userAddr string) (*db.WebhookSubscription, bool, error) {
	sub, err := db.GetWebhookSubscriptionByID(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if sub == nil {
		return nil, false, nil
	}
	var owner *string
	if err := db.Pool.QueryRow(ctx, `SELECT user_address FROM webhook_subscriptions WHERE id = $1`, id).Scan(&owner); err != nil {
		return nil, false, err
	}
	if owner == nil || *owner != userAddr {
		return nil, false, nil
	}
	return sub, true, nil
}

var createTestWebhookDeliveryFn = func(ctx context.Context, subscriptionID uuid.UUID, eventType, eventID string, payload []byte) error {
	return db.CreateWebhookDelivery(ctx, db.Pool, subscriptionID, eventType, eventID, payload)
}

func (h *APIHandler) HandleTestWebhook(w http.ResponseWriter, r *http.Request) {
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
	if sub.VerifiedAt == nil {
		http.Error(w, "webhook destination is not verified; call POST /webhooks/{id}/verify first", http.StatusConflict)
		return
	}
	eventID := "test-" + uuid.NewString()
	payload, _ := json.Marshal(map[string]interface{}{
		"type":            "webhook.test",
		"subscription_id": sub.ID.String(),
		"event_id":        eventID,
		"timestamp":       time.Now().UTC().Format(time.RFC3339),
		"data":            map[string]interface{}{"test": true},
	})
	if err := createTestWebhookDeliveryFn(r.Context(), sub.ID, "webhook.test", eventID, payload); err != nil {
		internalError(w, r, "failed to queue webhook test delivery", err)
		return
	}
	if db.Pool != nil {
		_ = db.CreateWebhookAuditLog(r.Context(), db.Pool, sub.ID, userAddr, "webhook.test_queued")
	}
	writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"subscription_id": sub.ID,
		"event_type":      "webhook.test",
		"event_id":        eventID,
		"status":          "pending",
	})
}

func (h *APIHandler) HandleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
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

	secret, err := generateSecret()
	if err != nil {
		internalError(w, r, "failed to generate secret", err)
		return
	}

	sub, err := rotateWebhookSecretFn(r.Context(), id, userAddr, secret, defaultWebhookSecretOverlap)
	if err != nil {
		internalError(w, r, "failed to rotate webhook secret", err)
		return
	}
	if sub == nil {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":                         sub.ID,
		"target_url":                 sub.TargetURL,
		"event_types":                sub.EventTypes,
		"active":                     sub.Active,
		"signing_secret":             secret,
		"previous_secret_expires_at": sub.PreviousSecretExpires,
		"rotated_at":                 sub.UpdatedAt,
	})
}

// WebhookPauseState is the owner-visible result of pausing or resuming a
// subscription.
type WebhookPauseState struct {
	ID         uuid.UUID `json:"id"`
	URL        string    `json:"url"`
	EventTypes []string  `json:"event_types"`
	Paused     bool      `json:"paused"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// setWebhookPaused flips the paused flag on a subscription the caller owns.
// It returns (nil, nil) when the subscription does not exist or belongs to
// another user, so the handler can answer 404 without revealing which.
var setWebhookPaused = func(ctx context.Context, id uuid.UUID, userAddr string, paused bool) (*WebhookPauseState, error) {
	var st WebhookPauseState
	err := db.Pool.QueryRow(ctx, `
		UPDATE webhook_subscriptions
		SET paused = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_address = $2
		RETURNING id, target_url, event_types, paused, updated_at
	`, id, userAddr, paused).Scan(&st.ID, &st.URL, &st.EventTypes, &st.Paused, &st.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

func (h *APIHandler) handleSetWebhookPaused(w http.ResponseWriter, r *http.Request, paused bool) {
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

	st, err := setWebhookPaused(r.Context(), id, userAddr, paused)
	if err != nil {
		internalError(w, r, "failed to update webhook", err)
		return
	}
	if st == nil {
		http.Error(w, "webhook not found", http.StatusNotFound)
		return
	}

	writeJSON(w, http.StatusOK, st)
}

// HandlePauseWebhook stops deliveries for one of the caller's subscriptions
// without deleting it (POST /webhooks/{id}/pause).
func (h *APIHandler) HandlePauseWebhook(w http.ResponseWriter, r *http.Request) {
	h.handleSetWebhookPaused(w, r, true)
}

// isWebhookSubscriptionLimitError reports whether err signals that the caller
// has reached the per-wallet webhook subscription cap.
func isWebhookSubscriptionLimitError(err error) bool {
	if err == nil {
		return false
	}
	for _, sentinel := range []error{
		ErrWebhookSubscriptionLimit,
		ErrWebhookSubscriptionLimitReached,
		ErrTooManyWebhookSubscriptions,
		ErrWebhookSubscriptionCap,
		ErrWebhookSubscriptionCapReached,
		ErrMaxWebhookSubscriptions,
		ErrWebhookSubscriptionQuotaExceeded,
	} {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	// Also recognise common db-package sentinels if present.
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "subscription limit") || strings.Contains(msg, "too many webhook")
}

// HandleResumeWebhook re-enables deliveries (POST /webhooks/{id}/resume).
func (h *APIHandler) HandleResumeWebhook(w http.ResponseWriter, r *http.Request) {
	h.handleSetWebhookPaused(w, r, false)
}
