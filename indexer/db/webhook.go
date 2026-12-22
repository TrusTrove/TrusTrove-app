package db

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type WebhookSubscription struct {
	ID                    uuid.UUID
	UserAddress           string
	TargetURL             string
	SigningSecret         string
	EventTypes            []string
	Active                bool
	Paused                bool
	CreatedAt             time.Time
	UpdatedAt             time.Time
	PreviousSecret        *string
	PreviousSecretExpires *time.Time
}

func GetWebhookSubscriptionsForEvent(ctx context.Context, eventType string) ([]WebhookSubscription, error) {
	rows, err := Pool.Query(ctx, `
		SELECT id, user_address, target_url, signing_secret, event_types, active, paused, created_at, updated_at
		FROM webhook_subscriptions
		WHERE active = TRUE
		  AND ($1 = ANY(event_types) OR event_types = '{}' OR event_types IS NULL)
	`, eventType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subs []WebhookSubscription
	for rows.Next() {
		var sub WebhookSubscription
		if err := rows.Scan(&sub.ID, &sub.UserAddress, &sub.TargetURL, &sub.SigningSecret, &sub.EventTypes, &sub.Active, &sub.Paused, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
			return nil, err
		}
		subs = append(subs, sub)
	}
	return subs, rows.Err()
}

func SetWebhookPaused(ctx context.Context, id uuid.UUID, userAddr string, paused bool) (*WebhookSubscription, error) {
	var sub WebhookSubscription
	err := Pool.QueryRow(ctx, `
		UPDATE webhook_subscriptions
		SET paused = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_address = $2
		RETURNING id, user_address, target_url, signing_secret, event_types, paused, created_at, updated_at
	`, id, userAddr, paused).Scan(
		&sub.ID, &sub.UserAddress, &sub.TargetURL, &sub.SigningSecret, &sub.EventTypes, &sub.Paused, &sub.CreatedAt, &sub.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &sub, nil
}
