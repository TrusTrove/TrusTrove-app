package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newAuditTestSubscription(t *testing.T, ctx context.Context, owner string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := Pool.QueryRow(ctx, `
		INSERT INTO webhook_subscriptions (user_address, target_url, event_types, signing_secret)
		VALUES ($1, 'https://example.invalid/audit', ARRAY['invoice.funded'], 'old-secret')
		RETURNING id
	`, owner).Scan(&id)
	if err != nil {
		t.Fatalf("insert audit test subscription: %v", err)
	}
	t.Cleanup(func() {
		_, _ = Pool.Exec(ctx, "DELETE FROM webhook_audit_logs WHERE subscription_id = $1", id)
		_, _ = Pool.Exec(ctx, "DELETE FROM webhook_deliveries WHERE subscription_id = $1", id)
		_, _ = Pool.Exec(ctx, "DELETE FROM webhook_subscriptions WHERE id = $1", id)
	})
	return id
}

func newAuditTestDelivery(t *testing.T, ctx context.Context, subID uuid.UUID, status, eventID string) int64 {
	t.Helper()
	var id int64
	err := Pool.QueryRow(ctx, `
		INSERT INTO webhook_deliveries (subscription_id, event_type, event_id, payload, status, attempts, max_attempts, last_error)
		VALUES ($1, 'invoice.funded', $2, '{}'::jsonb, $3, 5, 5, 'delivery failed')
		RETURNING id
	`, subID, eventID, status).Scan(&id)
	if err != nil {
		t.Fatalf("insert audit test delivery: %v", err)
	}
	return id
}

func TestCreateAndListWebhookAuditLogs(t *testing.T) {
	skipIfNoDBWebhooks(t)
	ctx := context.Background()
	owner := "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
	subID := newAuditTestSubscription(t, ctx, owner)

	if err := CreateWebhookAuditLog(ctx, Pool, subID, owner, "webhook.created"); err != nil {
		t.Fatalf("CreateWebhookAuditLog created: %v", err)
	}
	if err := CreateWebhookAuditLog(ctx, Pool, subID, owner, "webhook.deleted"); err != nil {
		t.Fatalf("CreateWebhookAuditLog deleted: %v", err)
	}
	if err := CreateWebhookAuditLog(ctx, nil, subID, owner, "webhook.ignored"); err != nil {
		t.Fatalf("CreateWebhookAuditLog with nil querier: %v", err)
	}

	logs, found, err := ListWebhookAuditLogs(ctx, subID, owner, 10)
	if err != nil {
		t.Fatalf("ListWebhookAuditLogs: %v", err)
	}
	if !found {
		t.Fatal("expected subscription to be found")
	}
	if len(logs) != 2 {
		t.Fatalf("expected 2 audit logs, got %d", len(logs))
	}
	if logs[0].Verb != "webhook.deleted" || logs[1].Verb != "webhook.created" {
		t.Errorf("unexpected audit order: %q, %q", logs[0].Verb, logs[1].Verb)
	}
	for _, l := range logs {
		if l.SubscriptionID != subID || l.Actor != owner {
			t.Errorf("unexpected audit row: %+v", l)
		}
	}

	limited, found, err := ListWebhookAuditLogs(ctx, subID, owner, 1)
	if err != nil || !found || len(limited) != 1 {
		t.Fatalf("ListWebhookAuditLogs limit=1: logs=%d found=%v err=%v", len(limited), found, err)
	}

	_, found, err = ListWebhookAuditLogs(ctx, subID, "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN", 10)
	if err != nil || found {
		t.Fatalf("expected wrong owner to not find subscription: found=%v err=%v", found, err)
	}

	_, found, err = ListWebhookAuditLogs(ctx, uuid.New(), owner, 10)
	if err != nil || found {
		t.Fatalf("expected unknown subscription to not be found: found=%v err=%v", found, err)
	}
}

func TestRequeueWebhookDelivery(t *testing.T) {
	skipIfNoDBWebhooks(t)
	ctx := context.Background()
	owner := "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
	subID := newAuditTestSubscription(t, ctx, owner)
	tag := time.Now().UnixNano()

	deadID := newAuditTestDelivery(t, ctx, subID, "dead_letter", fmt.Sprintf("dead-%d", tag))
	pendingID := newAuditTestDelivery(t, ctx, subID, "pending", fmt.Sprintf("pending-%d", tag))

	if d, found, err := RequeueWebhookDelivery(ctx, deadID, subID, "wrong-owner"); err != nil || found || d != nil {
		t.Fatalf("wrong owner: delivery=%v found=%v err=%v", d, found, err)
	}
	if d, found, err := RequeueWebhookDelivery(ctx, deadID, uuid.New(), owner); err != nil || found || d != nil {
		t.Fatalf("unknown subscription: delivery=%v found=%v err=%v", d, found, err)
	}
	if d, found, err := RequeueWebhookDelivery(ctx, 9223372036854775807, subID, owner); err != nil || !found || d != nil {
		t.Fatalf("unknown delivery: delivery=%v found=%v err=%v", d, found, err)
	}
	if d, found, err := RequeueWebhookDelivery(ctx, pendingID, subID, owner); err != nil || !found || d != nil {
		t.Fatalf("pending delivery: delivery=%v found=%v err=%v", d, found, err)
	}

	d, found, err := RequeueWebhookDelivery(ctx, deadID, subID, owner)
	if err != nil || !found || d == nil {
		t.Fatalf("RequeueWebhookDelivery: delivery=%v found=%v err=%v", d, found, err)
	}
	if d.Status != "pending" || d.LastError != nil {
		t.Errorf("unexpected requeued delivery: status=%q lastError=%v", d.Status, d.LastError)
	}
	var requeued bool
	if err := Pool.QueryRow(ctx, `SELECT requeued_at IS NOT NULL FROM webhook_deliveries WHERE id = $1`, deadID).Scan(&requeued); err != nil || !requeued {
		t.Fatalf("expected requeued_at to be set: requeued=%v err=%v", requeued, err)
	}

	logs, found, err := ListWebhookAuditLogs(ctx, subID, owner, 10)
	if err != nil || !found || len(logs) != 1 || logs[0].Verb != "webhook.delivery_requeued" {
		t.Fatalf("expected requeue audit log: logs=%+v found=%v err=%v", logs, found, err)
	}

	if d, found, err := RequeueWebhookDelivery(ctx, deadID, subID, owner); err != nil || !found || d != nil {
		t.Fatalf("already requeued delivery: delivery=%v found=%v err=%v", d, found, err)
	}
}

func TestRotateWebhookSubscriptionSecret(t *testing.T) {
	skipIfNoDBWebhooks(t)
	ctx := context.Background()
	owner := "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
	subID := newAuditTestSubscription(t, ctx, owner)

	if sub, err := RotateWebhookSubscriptionSecret(ctx, uuid.New(), owner, "new-secret", time.Hour); err != nil || sub != nil {
		t.Fatalf("unknown subscription: sub=%v err=%v", sub, err)
	}
	if sub, err := RotateWebhookSubscriptionSecret(ctx, subID, "wrong-owner", "new-secret", time.Hour); err != nil || sub != nil {
		t.Fatalf("wrong owner: sub=%v err=%v", sub, err)
	}

	sub, err := RotateWebhookSubscriptionSecret(ctx, subID, owner, "new-secret", time.Hour)
	if err != nil || sub == nil {
		t.Fatalf("RotateWebhookSubscriptionSecret: sub=%v err=%v", sub, err)
	}
	if sub.SigningSecret != "new-secret" || sub.PreviousSigningSecret == nil || *sub.PreviousSigningSecret != "old-secret" {
		t.Errorf("unexpected rotated secret: secret=%q previous=%v", sub.SigningSecret, sub.PreviousSigningSecret)
	}
	if sub.PreviousSecretExpires == nil {
		t.Error("expected PreviousSecretExpires to be set")
	}
}
