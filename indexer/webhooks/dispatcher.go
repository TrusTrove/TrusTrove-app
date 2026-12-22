package webhooks

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"trusttrove/indexer/db"
)

// DispatchEvent queues delivery attempts for all active, non-paused webhook subscriptions matching the event type.
func DispatchEvent(ctx context.Context, eventType string, eventID string, payload interface{}) error {
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	subs, err := db.GetWebhookSubscriptionsForEvent(ctx, eventType)
	if err != nil {
		return fmt.Errorf("get webhook subscriptions: %w", err)
	}

	for _, sub := range subs {
		if sub.Paused {
			continue
		}
		_, err := db.CreateWebhookDelivery(ctx, db.WebhookDelivery{
			SubscriptionID: sub.ID,
			EventType:      eventType,
			EventID:        eventID,
			Payload:        rawPayload,
			MaxAttempts:    5,
			NextAttemptAt:  time.Now(),
			Status:         "pending",
			EndpointURL:    sub.TargetURL,
			EndpointSecret: sub.SigningSecret,
		})
		if err != nil {
			slog.Error("failed to queue webhook delivery", "sub_id", sub.ID, "err", err)
		}
	}

	return nil
}
