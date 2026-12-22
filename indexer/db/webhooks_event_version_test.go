package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestPayloadEventVersion(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		want    string
	}{
		{"explicit version", `{"schema_version":"2.1","event_id":"e"}`, "2.1"},
		{"missing version falls back to default", `{"event_id":"e"}`, DefaultWebhookEventVersion},
		{"empty version falls back to default", `{"schema_version":""}`, DefaultWebhookEventVersion},
		{"invalid JSON falls back to default", `not json`, DefaultWebhookEventVersion},
		{"empty payload falls back to default", ``, DefaultWebhookEventVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := payloadEventVersion([]byte(tt.payload)); got != tt.want {
				t.Errorf("payloadEventVersion(%q) = %q, want %q", tt.payload, got, tt.want)
			}
		})
	}
}

// TestCreateWebhookDeliveryVersioned_PersistsImmutablePayload checks that the
// serialized payload and event version are stored at enqueue time and that a
// duplicate enqueue for the same event cannot overwrite them.
func TestCreateWebhookDeliveryVersioned_PersistsImmutablePayload(t *testing.T) {
	skipIfNoDBWebhooks(t)
	ctx := context.Background()

	sub := &WebhookSubscription{
		TargetURL:     "https://example.com/webhook",
		EventTypes:    []string{"invoice.created"},
		SigningSecret: "test-secret-123",
		Active:        true,
	}
	if err := CreateWebhookSubscription(ctx, sub); err != nil {
		t.Fatalf("CreateWebhookSubscription: %v", err)
	}
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(ctx, "DELETE FROM webhook_deliveries WHERE subscription_id = $1", sub.ID)
			_, _ = Pool.Exec(ctx, "DELETE FROM webhook_subscriptions WHERE id = $1", sub.ID)
		}
	})

	original := []byte(`{"schema_version":"1.0","event_id":"evt_immutable","data":{"status":"Created"}}`)
	if err := CreateWebhookDeliveryVersioned(ctx, Pool, sub.ID, "invoice.created", "evt_immutable", original, "1.0"); err != nil {
		t.Fatalf("CreateWebhookDeliveryVersioned: %v", err)
	}
	// A second enqueue for the same event (for example after the invoice
	// changed) must not replace the stored bytes.
	changed := []byte(`{"schema_version":"9.9","event_id":"evt_immutable","data":{"status":"Funded"}}`)
	if err := CreateWebhookDeliveryVersioned(ctx, Pool, sub.ID, "invoice.created", "evt_immutable", changed, "9.9"); err != nil {
		t.Fatalf("second CreateWebhookDeliveryVersioned: %v", err)
	}

	var (
		subID   uuid.UUID
		payload []byte
		version string
		count   int
	)
	row := Pool.QueryRow(ctx, `SELECT subscription_id, payload, event_version, COUNT(*) OVER ()
		FROM webhook_deliveries WHERE subscription_id = $1 AND event_id = 'evt_immutable'`, sub.ID)
	if err := row.Scan(&subID, &payload, &version, &count); err != nil {
		t.Fatalf("scan delivery: %v", err)
	}
	if count != 1 {
		t.Errorf("delivery rows = %d, want 1", count)
	}
	if string(payload) != string(original) {
		t.Errorf("payload = %s, want original bytes %s", payload, original)
	}
	if version != "1.0" {
		t.Errorf("event_version = %q, want 1.0", version)
	}
}
