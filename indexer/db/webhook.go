package db

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// WebhookDelivery struct is defined in webhooks.go to avoid duplication.


// ListPendingWebhookDeliveriesForTest lists pending webhook deliveries for a subscription in tests.
func ListPendingWebhookDeliveriesForTest(ctx context.Context, q Querier, subscriptionID uuid.UUID) ([]WebhookDelivery, error) {
	rows, err := q.Query(ctx, `
		SELECT id, subscription_id, event_type, event_id, payload, event_version, attempts, max_attempts, next_attempt_at, status, endpoint_url, endpoint_secret, last_status, last_error, created_at, updated_at
		FROM webhook_deliveries
		WHERE subscription_id = $1 AND status = 'pending'
		ORDER BY created_at ASC
	`, subscriptionID)
	if err != nil {
		return nil, err
}
	defer rows.Close()

	var deliveries []WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.SubscriptionID, &d.EventType, &d.EventID, &d.Payload, &d.EventVersion, &d.Attempts, &d.MaxAttempts, &d.NextAttemptAt, &d.Status, &d.EndpointURL, &d.EndpointSecret, &d.LastStatus, &d.LastError, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}
// EnqueueWebhookDelivery persists an immutable serialized payload and event version at enqueue time.
func EnqueueWebhookDelivery(ctx context.Context, q Querier, subscriptionID uuid.UUID, eventType, eventID string, payload json.RawMessage, eventVersion, endpointURL, endpointSecret string) error {
	query := `
		INSERT INTO webhook_deliveries (
			subscription_id, event_type, event_id, payload, event_version, attempts, max_attempts, next_attempt_at, status, endpoint_url, endpoint_secret, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, 0, 5, NOW(), 'pending', $6, $7, NOW(), NOW()
		)
	`
	_, err := q.Exec(ctx, query, subscriptionID, eventType, eventID, []byte(payload), eventVersion, endpointURL, endpointSecret)
	return err
}

// NewTestWebhookSubscription creates a webhook subscription for testing.
func NewTestWebhookSubscription(t interface { Fatalf(string, ...any) }, ctx context.Context, q Querier, url, secret string, eventTypes []string) uuid.UUID {
	sub := &WebhookSubscription{
		TargetURL:     url,
		EventTypes:    eventTypes,
		SigningSecret: secret,
		Active:        true,
	}
	if err := CreateWebhookSubscription(ctx, sub); err != nil {
		t.Fatalf("NewTestWebhookSubscription: %v", err)
	}
	return sub.ID
}

// ListPendingWebhookDeliveriesForTest lists pending webhook deliveries for a subscription in tests.

