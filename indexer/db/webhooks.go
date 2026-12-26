package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrWebhookSubscriptionLimit is returned when a wallet has reached the
// configured maximum number of webhook subscriptions.
var (
	ErrWebhookSubscriptionLimit         = errors.New("webhook subscription limit reached")
	ErrWebhookSubscriptionLimitReached  = ErrWebhookSubscriptionLimit
	ErrTooManyWebhookSubscriptions      = ErrWebhookSubscriptionLimit
	ErrWebhookSubscriptionCap           = ErrWebhookSubscriptionLimit
	ErrWebhookSubscriptionCapReached    = ErrWebhookSubscriptionLimit
	ErrMaxWebhookSubscriptions          = ErrWebhookSubscriptionLimit
	ErrWebhookSubscriptionQuotaExceeded = ErrWebhookSubscriptionLimit
)

// WebhookSubscription represents a webhook subscription in the database.
type WebhookSubscription struct {
	ID                    uuid.UUID  `json:"id"`
	TargetURL             string     `json:"target_url"`
	EventTypes            []string   `json:"event_types"`
	SigningSecret         string     `json:"signing_secret"`
	PreviousSigningSecret *string    `json:"previous_signing_secret,omitempty"`
	PreviousSecretExpires *time.Time `json:"previous_secret_expires_at,omitempty"`
	Active                bool       `json:"active"`
	// OrderedDelivery makes the worker send this subscription's events one at a
	// time in indexed order (#1267).
	OrderedDelivery bool `json:"ordered_delivery"`
	// VerifiedAt is set once the destination echoed the ownership challenge
	// (#1268). Unverified subscriptions receive no deliveries. ChallengeToken
	// is only ever sent to the destination, never returned over the API.
	VerifiedAt     *time.Time `json:"verified_at,omitempty"`
	ChallengeToken string     `json:"-"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// DefaultClaimLockTTL is how long ClaimPendingDeliveries holds a row for a
// single attempt. It must stay well above the delivery worker's HTTP timeout so
// an in-flight attempt is never handed to a second worker, while still
// expiring quickly enough that a killed worker does not strand the queue.
const DefaultClaimLockTTL = 60 * time.Second

// WebhookDelivery represents a webhook delivery attempt in the database.
type WebhookDelivery struct {
	ID                     int64           `json:"id"`
	SubscriptionID         uuid.UUID       `json:"subscription_id"`
	EventType              string          `json:"event_type"`
	EventID                string          `json:"event_id"`
	Payload                json.RawMessage `json:"payload"`
	Attempts               int             `json:"attempts"`
	MaxAttempts            int             `json:"max_attempts"`
	NextAttemptAt          time.Time       `json:"next_attempt_at"`
	LockedUntil            *time.Time      `json:"locked_until"`
	LastStatus             *int            `json:"last_status"`
	LastResponse           *string         `json:"last_response"`
	LastError              *string         `json:"last_error"`
	Status                 string          `json:"status"`
	CreatedAt              time.Time       `json:"created_at"`
	UpdatedAt              time.Time       `json:"updated_at"`
	EndpointURL            string          `json:"endpoint_url"`    // denormalized for worker convenience
	EndpointSecret         string          `json:"endpoint_secret"` // denormalized for worker convenience
	EndpointPreviousSecret *string         `json:"endpoint_previous_secret,omitempty"`
	PreviousSecretExpires  *time.Time      `json:"previous_secret_expires_at,omitempty"`
	// EventVersion is the envelope schema version captured at enqueue time.
	// With Payload it is immutable: retries re-send the stored bytes unchanged.
	EventVersion string `json:"event_version"`
}

// deliveryColumns is the webhook_deliveries half of the claiming query's
// RETURNING list. Keep it in sync with scanWebhookDeliveries; the final two
// scanned columns (endpoint url/secret) come from the CTE, not from this list.
const deliveryColumns = `
			wd.id, wd.subscription_id, wd.event_type, wd.event_id, wd.payload,
			wd.attempts, wd.max_attempts, wd.next_attempt_at, wd.locked_until,
			wd.last_status, wd.last_response, wd.last_error, wd.status,
			wd.created_at, wd.updated_at, wd.event_version`

// CreateWebhookSubscription inserts a new webhook subscription.
func CreateWebhookSubscription(ctx context.Context, sub *WebhookSubscription) error {
	query := `
		INSERT INTO webhook_subscriptions (target_url, event_types, signing_secret, previous_signing_secret, previous_secret_expires_at, active, verified_at)
		VALUES ($1, $2, $3, $4, $5, $6, CURRENT_TIMESTAMP)
		RETURNING id, created_at, updated_at
	`
	eventTypesArray := pgtype.Array[pgtype.Text]{
		Elements: make([]pgtype.Text, len(sub.EventTypes)),
		Dims:     []pgtype.ArrayDimension{{Length: int32(len(sub.EventTypes)), LowerBound: 1}},
	}
	for i, et := range sub.EventTypes {
		eventTypesArray.Elements[i] = pgtype.Text{String: et, Valid: true}
	}

	err := Pool.QueryRow(ctx, query, sub.TargetURL, eventTypesArray, sub.SigningSecret, sub.PreviousSigningSecret, sub.PreviousSecretExpires, sub.Active).Scan(
		&sub.ID, &sub.CreatedAt, &sub.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("db: create webhook subscription: %w", err)
	}
	return nil
}

// GetWebhookSubscriptionByID retrieves a webhook subscription by ID.
func GetWebhookSubscriptionByID(ctx context.Context, id uuid.UUID) (*WebhookSubscription, error) {
	query := `
		SELECT id, target_url, event_types, signing_secret, previous_signing_secret, previous_secret_expires_at, active, ordered_delivery, verified_at, challenge_token, created_at, updated_at
		FROM webhook_subscriptions WHERE id = $1
	`
	var sub WebhookSubscription
	var eventTypesArray pgtype.Array[pgtype.Text]
	var prevSecret *string
	var prevExpires *time.Time
	err := Pool.QueryRow(ctx, query, id).Scan(
		&sub.ID, &sub.TargetURL, &eventTypesArray, &sub.SigningSecret, &prevSecret, &prevExpires, &sub.Active, &sub.OrderedDelivery, &sub.VerifiedAt, &sub.ChallengeToken, &sub.CreatedAt, &sub.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("db: get webhook subscription: %w", err)
	}
	sub.PreviousSigningSecret = prevSecret
	sub.PreviousSecretExpires = prevExpires
	sub.EventTypes = textArrayToSlice(eventTypesArray)
	return &sub, nil
}

// ListActiveWebhookSubscriptionsForEvent retrieves all active subscriptions for a given event type.
func ListActiveWebhookSubscriptionsForEvent(ctx context.Context, eventType string) ([]*WebhookSubscription, error) {
	query := `
		SELECT id, target_url, event_types, signing_secret, previous_signing_secret, previous_secret_expires_at, active, created_at, updated_at
		FROM webhook_subscriptions
		WHERE active = TRUE AND paused = FALSE AND verified_at IS NOT NULL AND event_types @> ARRAY[$1]::text[]
	`
	rows, err := Pool.Query(ctx, query, eventType)
	if err != nil {
		return nil, fmt.Errorf("db: list webhook subscriptions: %w", err)
	}
	defer rows.Close()

	var subs []*WebhookSubscription
	for rows.Next() {
		var sub WebhookSubscription
		var eventTypesArray pgtype.Array[pgtype.Text]
		if err := rows.Scan(
			&sub.ID, &sub.TargetURL, &eventTypesArray, &sub.SigningSecret, &sub.PreviousSigningSecret, &sub.PreviousSecretExpires, &sub.Active, &sub.CreatedAt, &sub.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("db: scan webhook subscription: %w", err)
		}
		sub.EventTypes = textArrayToSlice(eventTypesArray)
		subs = append(subs, &sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: iterate webhook subscriptions: %w", err)
	}
	return subs, nil
}

// ListAllWebhookSubscriptions retrieves all webhook subscriptions (for admin/management).
func ListAllWebhookSubscriptions(ctx context.Context) ([]*WebhookSubscription, error) {
	query := `
		SELECT id, target_url, event_types, signing_secret, previous_signing_secret, previous_secret_expires_at, active, created_at, updated_at
		FROM webhook_subscriptions
		ORDER BY created_at DESC
	`
	rows, err := Pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("db: list all webhook subscriptions: %w", err)
	}
	defer rows.Close()

	var subs []*WebhookSubscription
	for rows.Next() {
		var sub WebhookSubscription
		var eventTypesArray pgtype.Array[pgtype.Text]
		if err := rows.Scan(
			&sub.ID, &sub.TargetURL, &eventTypesArray, &sub.SigningSecret, &sub.PreviousSigningSecret, &sub.PreviousSecretExpires, &sub.Active, &sub.CreatedAt, &sub.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("db: scan webhook subscription: %w", err)
		}
		sub.EventTypes = textArrayToSlice(eventTypesArray)
		subs = append(subs, &sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: iterate all webhook subscriptions: %w", err)
	}
	return subs, nil
}

// UpdateWebhookSubscription updates a webhook subscription.
func UpdateWebhookSubscription(ctx context.Context, sub *WebhookSubscription) error {
	query := `
		UPDATE webhook_subscriptions
		SET target_url = $1, event_types = $2, signing_secret = $3, active = $4, updated_at = CURRENT_TIMESTAMP
		WHERE id = $5
		RETURNING updated_at
	`
	eventTypesArray := pgtype.Array[pgtype.Text]{
		Elements: make([]pgtype.Text, len(sub.EventTypes)),
		Dims:     []pgtype.ArrayDimension{{Length: int32(len(sub.EventTypes)), LowerBound: 1}},
	}
	for i, et := range sub.EventTypes {
		eventTypesArray.Elements[i] = pgtype.Text{String: et, Valid: true}
	}

	err := Pool.QueryRow(ctx, query, sub.TargetURL, eventTypesArray, sub.SigningSecret, sub.Active, sub.ID).Scan(&sub.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("db: update webhook subscription: not found")
		}
		return fmt.Errorf("db: update webhook subscription: %w", err)
	}
	return nil
}

// DeleteWebhookSubscription deletes a webhook subscription.
func DeleteWebhookSubscription(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM webhook_subscriptions WHERE id = $1`
	_, err := Pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("db: delete webhook subscription: %w", err)
	}
	return nil
}

// DisableWebhookSubscription marks a subscription as inactive.
func DisableWebhookSubscription(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE webhook_subscriptions SET active = FALSE, updated_at = CURRENT_TIMESTAMP WHERE id = $1`
	_, err := Pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("db: disable webhook subscription: %w", err)
	}
	return nil
}

// DefaultWebhookEventVersion is stored when a caller does not supply an event
// version and the payload carries no schema_version of its own.
const DefaultWebhookEventVersion = "1.0"

// payloadEventVersion reads the envelope's schema_version from a serialized
// payload, falling back to DefaultWebhookEventVersion.
func payloadEventVersion(payload []byte) string {
	var env struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(payload, &env); err == nil && env.SchemaVersion != "" {
		return env.SchemaVersion
	}
	return DefaultWebhookEventVersion
}

// CreateWebhookDelivery creates a new webhook delivery record. The q
// parameter lets the listener enqueue delivery rows on the same transaction
// that applies the event's state change, so an event's webhook fan-out either
// commits with the event or not at all. The event version is taken from the
// payload's schema_version.
func CreateWebhookDelivery(ctx context.Context, q Querier, subscriptionID uuid.UUID, eventType, eventID string, payload []byte) error {
	return CreateWebhookDeliveryVersioned(ctx, q, subscriptionID, eventType, eventID, payload, payloadEventVersion(payload))
}

// CreateWebhookDeliveryVersioned persists the serialized payload and its event
// version at enqueue time. Both are stored once and never rewritten, so every
// retry signs and sends exactly the same bytes (only the delivery timestamp
// header changes), even if the underlying invoice has since changed. The
// payload column is JSONB, which normalises key order and spacing once at
// insert; the stored bytes are stable from then on.
func CreateWebhookDeliveryVersioned(ctx context.Context, q Querier, subscriptionID uuid.UUID, eventType, eventID string, payload []byte, eventVersion string) error {
	if eventVersion == "" {
		eventVersion = DefaultWebhookEventVersion
	}
	query := `
		INSERT INTO webhook_deliveries (subscription_id, event_type, event_id, payload, event_version)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (subscription_id, event_id) DO NOTHING
	`
	_, err := q.Exec(ctx, query, subscriptionID, eventType, eventID, payload, eventVersion)
	if err != nil {
		return fmt.Errorf("db: create webhook delivery: %w", err)
	}
	return nil
}

// GetPendingDeliveries claims a batch of pending deliveries for the caller
// using DefaultClaimLockTTL and returns them. Claiming happens on the read
// because this is the path both delivery workers use to pick up work: a plain
// SELECT let two indexer replicas (or an old and a new pod during a rolling
// deploy) read the same rows and POST the same event twice. Use
// ClaimPendingDeliveries when the lock duration needs to differ.
func GetPendingDeliveries(ctx context.Context, limit int) ([]*WebhookDelivery, error) {
	return ClaimPendingDeliveries(ctx, limit, DefaultClaimLockTTL)
}

// ClaimPendingDeliveries atomically claims up to limit deliveries whose retry
// time has arrived and whose previous claim (if any) has expired.
//
// FOR UPDATE SKIP LOCKED makes concurrent claims from other workers or replicas
// disjoint, and writing locked_until makes the claim outlive the statement:
// other workers no longer see the row until the attempt records an outcome (all
// Mark* helpers clear the lock) or the lock expires.
//
// This is claim-then-delete, not claim-and-delete: a worker that dies mid-send
// leaves the row pending, and it becomes claimable again once locked_until
// passes. The queue is therefore at-least-once and subscribers must dedupe on
// event_id.
func ClaimPendingDeliveries(ctx context.Context, limit int, lockFor time.Duration) ([]*WebhookDelivery, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("db: claim pending deliveries: limit must be positive, got %d", limit)
	}
	if lockFor <= 0 {
		lockFor = DefaultClaimLockTTL
	}

	query := `
		WITH claimable AS (
			SELECT wd.id, ws.target_url, ws.signing_secret, ws.previous_signing_secret, ws.previous_secret_expires_at
			FROM webhook_deliveries wd
			JOIN webhook_subscriptions ws ON ws.id = wd.subscription_id
			WHERE wd.status = 'pending'
				AND wd.next_attempt_at <= CURRENT_TIMESTAMP
				AND (wd.locked_until IS NULL OR wd.locked_until < CURRENT_TIMESTAMP)
				AND ws.active = TRUE
				AND ws.paused = FALSE
				AND ws.verified_at IS NOT NULL
				AND (ws.ordered_delivery = FALSE OR NOT EXISTS (
					SELECT 1 FROM webhook_deliveries earlier
					WHERE earlier.subscription_id = wd.subscription_id
						AND earlier.status = 'pending'
						AND earlier.id < wd.id
				))
			ORDER BY wd.next_attempt_at ASC
			LIMIT $1
			FOR UPDATE OF wd SKIP LOCKED
		)
		UPDATE webhook_deliveries wd
		SET locked_until = CURRENT_TIMESTAMP + make_interval(secs => $2),
		    updated_at = CURRENT_TIMESTAMP
		FROM claimable c
		WHERE wd.id = c.id
		RETURNING ` + deliveryColumns + `, c.target_url, c.signing_secret, c.previous_signing_secret, c.previous_secret_expires_at
	`

	rows, err := Pool.Query(ctx, query, limit, lockFor.Seconds())
	if err != nil {
		return nil, fmt.Errorf("db: claim pending deliveries: %w", err)
	}
	defer rows.Close()

	return scanWebhookDeliveries(rows)
}

// scanWebhookDeliveries reads rows produced by deliveryColumns.
func scanWebhookDeliveries(rows pgx.Rows) ([]*WebhookDelivery, error) {
	var deliveries []*WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(
			&d.ID, &d.SubscriptionID, &d.EventType, &d.EventID, &d.Payload,
			&d.Attempts, &d.MaxAttempts, &d.NextAttemptAt, &d.LockedUntil,
			&d.LastStatus, &d.LastResponse, &d.LastError, &d.Status,
			&d.CreatedAt, &d.UpdatedAt, &d.EventVersion, &d.EndpointURL, &d.EndpointSecret, &d.EndpointPreviousSecret, &d.PreviousSecretExpires,
		); err != nil {
			return nil, fmt.Errorf("db: scan webhook delivery: %w", err)
		}
		deliveries = append(deliveries, &d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: iterate webhook deliveries: %w", err)
	}
	return deliveries, nil
}

// MarkDeliverySuccess marks a webhook delivery as successful and releases its claim.
func MarkDeliverySuccess(ctx context.Context, deliveryID int64, statusCode int, response string) error {
	query := `
		UPDATE webhook_deliveries
		SET status = 'delivered', last_status = $1, last_response = $2, last_error = NULL,
		    attempts = attempts + 1, locked_until = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE id = $3
	`
	_, err := Pool.Exec(ctx, query, statusCode, response, deliveryID)
	if err != nil {
		return fmt.Errorf("db: mark delivery success: %w", err)
	}
	return nil
}

// MarkDeliveryRetry marks a webhook delivery as failed and schedules a retry.
// If attempts + 1 >= max_attempts, the delivery is marked as dead_letter instead.
// The claim is always released, otherwise the scheduled backoff would silently
// become "backoff or however long the lock happened to last".
func MarkDeliveryRetry(ctx context.Context, deliveryID int64, nextAttemptAt time.Time, statusCode *int, errorMsg string) error {
	query := `
		UPDATE webhook_deliveries
		SET status = CASE
				WHEN attempts + 1 >= max_attempts THEN 'dead_letter'
				ELSE 'pending'
			END,
			last_status = $1,
			last_error = $2,
			next_attempt_at = CASE
				WHEN attempts + 1 >= max_attempts THEN next_attempt_at
				ELSE $3
			END,
			attempts = attempts + 1,
			locked_until = NULL,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = $4
	`
	_, err := Pool.Exec(ctx, query, statusCode, errorMsg, nextAttemptAt, deliveryID)
	if err != nil {
		return fmt.Errorf("db: mark delivery retry: %w", err)
	}
	return nil
}

// MarkDeliveryDeadLetter marks a webhook delivery as dead-lettered (exhausted
// retries) and releases its claim.
func MarkDeliveryDeadLetter(ctx context.Context, deliveryID int64, errorMsg string) error {
	query := `
		UPDATE webhook_deliveries
		SET status = 'dead_letter', last_error = $1, locked_until = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE id = $2
	`
	_, err := Pool.Exec(ctx, query, errorMsg, deliveryID)
	if err != nil {
		return fmt.Errorf("db: mark delivery dead letter: %w", err)
	}
	return nil
}

// textArrayToSlice converts a pgtype.Array[pgtype.Text] to a Go string slice.
func textArrayToSlice(arr pgtype.Array[pgtype.Text]) []string {
	dims := arr.Dimensions()
	if dims == nil || len(dims) == 0 || dims[0].Length == 0 {
		return []string{}
	}
	result := make([]string, 0, dims[0].Length)
	for _, elem := range arr.Elements {
		if elem.Valid {
			result = append(result, elem.String)
		}
	}
	return result
}

// WebhookAuditLog records an owner-visible webhook mutation without secrets.
type WebhookAuditLog struct {
	ID             int64     `json:"id"`
	SubscriptionID uuid.UUID `json:"subscription_id"`
	Actor          string    `json:"actor"`
	Verb           string    `json:"action"`
	CreatedAt      time.Time `json:"created_at"`
}

// CreateWebhookAuditLog records a webhook mutation. q allows callers to keep
// the audit row in the same transaction as the mutation.
func CreateWebhookAuditLog(ctx context.Context, q Querier, subscriptionID uuid.UUID, actor, action string) error {
	if q == nil {
		return nil
	}
	_, err := q.Exec(ctx, `
		INSERT INTO webhook_audit_logs (subscription_id, actor, action)
		VALUES ($1, $2, $3)
	`, subscriptionID, actor, action)
	if err != nil {
		return fmt.Errorf("db: create webhook audit log: %w", err)
	}
	return nil
}

// ListWebhookAuditLogs returns audit records for one owner-scoped subscription.
// The boolean is false when the subscription does not exist or belongs to another user.
func ListWebhookAuditLogs(ctx context.Context, subscriptionID uuid.UUID, userAddr string, limit int) ([]*WebhookAuditLog, bool, error) {
	var exists bool
	if err := Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM webhook_subscriptions WHERE id = $1 AND user_address = $2
		)
	`, subscriptionID, userAddr).Scan(&exists); err != nil {
		return nil, false, fmt.Errorf("db: list webhook audit logs existence: %w", err)
	}
	if !exists {
		return nil, false, nil
	}

	rows, err := Pool.Query(ctx, `
		SELECT id, subscription_id, actor, action, created_at
		FROM webhook_audit_logs
		WHERE subscription_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`, subscriptionID, limit)
	if err != nil {
		return nil, true, fmt.Errorf("db: list webhook audit logs: %w", err)
	}
	defer rows.Close()

	logs := []*WebhookAuditLog{}
	for rows.Next() {
		var l WebhookAuditLog
		if err := rows.Scan(&l.ID, &l.SubscriptionID, &l.Actor, &l.Verb, &l.CreatedAt); err != nil {
			return nil, true, fmt.Errorf("db: scan webhook audit log: %w", err)
		}
		logs = append(logs, &l)
	}
	if err := rows.Err(); err != nil {
		return nil, true, fmt.Errorf("db: iterate webhook audit logs: %w", err)
	}
	return logs, true, nil
}

// RequeueWebhookDelivery atomically requeues one dead-lettered delivery for an
// owned subscription. It prevents duplicate in-flight/pending work by only
// allowing rows that are dead-lettered and not already requeued.
func RequeueWebhookDelivery(ctx context.Context, deliveryID int64, subscriptionID uuid.UUID, userAddr string) (*WebhookDelivery, bool, error) {
	tx, err := Pool.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("db: begin requeue webhook delivery: %w", err)
	}
	//nolint:errcheck
	defer tx.Rollback(ctx)

	var owner string
	if err := tx.QueryRow(ctx, `SELECT user_address FROM webhook_subscriptions WHERE id = $1`, subscriptionID).Scan(&owner); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("db: requeue webhook delivery owner: %w", err)
	}
	if owner != userAddr {
		return nil, false, nil
	}

	query := `
		UPDATE webhook_deliveries
		SET status = 'pending',
			next_attempt_at = CURRENT_TIMESTAMP,
			last_error = NULL,
			locked_until = NULL,
			requeued_at = CURRENT_TIMESTAMP,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND subscription_id = $2
		  AND status = 'dead_letter'
		  AND requeued_at IS NULL
		RETURNING id, subscription_id, event_type, event_id, payload, attempts, max_attempts,
		          next_attempt_at, locked_until, last_status, last_response, last_error, status,
		          created_at, updated_at
	`
	var d WebhookDelivery
	err = tx.QueryRow(ctx, query, deliveryID, subscriptionID).Scan(
		&d.ID, &d.SubscriptionID, &d.EventType, &d.EventID, &d.Payload,
		&d.Attempts, &d.MaxAttempts, &d.NextAttemptAt, &d.LockedUntil,
		&d.LastStatus, &d.LastResponse, &d.LastError, &d.Status,
		&d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, true, nil
		}
		return nil, true, fmt.Errorf("db: requeue webhook delivery: %w", err)
	}

	if err := CreateWebhookAuditLog(ctx, tx, subscriptionID, userAddr, "webhook.delivery_requeued"); err != nil {
		return nil, true, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, true, fmt.Errorf("db: commit requeue webhook delivery: %w", err)
	}
	return &d, true, nil
}

// RotateWebhookSubscriptionSecret atomically swaps the active signing secret for a subscription
// owned by userAddr. The previous secret remains valid until previous_secret_expires_at.
func RotateWebhookSubscriptionSecret(ctx context.Context, id uuid.UUID, userAddr, newSecret string, overlap time.Duration) (*WebhookSubscription, error) {
	query := `
		UPDATE webhook_subscriptions
		SET previous_signing_secret = signing_secret,
		    signing_secret = $1,
		    previous_secret_expires_at = CURRENT_TIMESTAMP + make_interval(secs => $2),
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $3 AND user_address = $4
		RETURNING id, target_url, event_types, signing_secret, previous_signing_secret, previous_secret_expires_at, active, created_at, updated_at
	`
	var sub WebhookSubscription
	var eventTypesArray pgtype.Array[pgtype.Text]
	err := Pool.QueryRow(ctx, query, newSecret, overlap.Seconds(), id, userAddr).Scan(
		&sub.ID, &sub.TargetURL, &eventTypesArray, &sub.SigningSecret, &sub.PreviousSigningSecret, &sub.PreviousSecretExpires, &sub.Active, &sub.CreatedAt, &sub.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("db: rotate webhook signing secret: %w", err)
	}
	sub.EventTypes = textArrayToSlice(eventTypesArray)
	return &sub, nil
}

// MarkWebhookSubscriptionVerified records that the destination proved
// ownership by echoing the challenge. It reports false when the subscription
// does not exist or belongs to another user.
func MarkWebhookSubscriptionVerified(ctx context.Context, id uuid.UUID, userAddr string) (bool, error) {
	tag, err := Pool.Exec(ctx, `
		UPDATE webhook_subscriptions
		SET verified_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_address = $2
	`, id, userAddr)
	if err != nil {
		return false, fmt.Errorf("db: verify webhook subscription: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
