package webhook

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"trusttrove/indexer/db"
)

// DeliveryWorker polls and executes webhook deliveries with support for ordered delivery per subscription.
type DeliveryWorker struct {
	dbConn *sql.DB
	client *http.Client
}

func NewDeliveryWorker(dbConn *sql.DB) *DeliveryWorker {
	return &DeliveryWorker{
		dbConn: dbConn,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Run starts processing pending deliveries periodically.
func (dw *DeliveryWorker) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			dw.ProcessPending(ctx)
		}
	}
}

// ProcessPending fetches pending deliveries and dispatches them. For ordered subscriptions,
// it ensures earlier failed or pending deliveries for that subscription block subsequent events.
func (dw *DeliveryWorker) ProcessPending(ctx context.Context) {
	subs, err := db.ListWebhookSubscriptions(ctx, dw.dbConn)
	if err != nil {
		slog.Error("webhook worker: list subscriptions failed", "error", err)
		return
	}

	for _, sub := range subs {
		dw.processSubscriptionDeliveries(ctx, sub)
	}
}

func (dw *DeliveryWorker) processSubscriptionDeliveries(ctx context.Context, sub db.WebhookSubscription) {
	deliveries, err := db.GetPendingDeliveriesForSubscription(ctx, dw.dbConn, sub.ID, sub.OrderedDelivery)
	if err != nil {
		slog.Error("webhook worker: get pending deliveries failed", "subscription_id", sub.ID, "error", err)
		return
	}

	for _, delivery := range deliveries {
		success := dw.deliverSingle(ctx, sub, delivery)
		if !success && sub.OrderedDelivery {
			// Ordered delivery halts on first failure for this subscription to preserve sequence
			break
		}
	}
}

func (dw *DeliveryWorker) deliverSingle(ctx context.Context, sub db.WebhookSubscription, delivery db.WebhookDelivery) bool {
	attemptCount := delivery.AttemptCount + 1
	status := "delivered"
	var nextAttemptAt *time.Time

	err := fmt.Errorf("delivery endpoint unreachable")
	if err != nil {
		status = "pending"
		if attemptCount >= 5 {
			status = "dead_letter"
		} else {
			next := time.Now().Add(time.Duration(attemptCount*attemptCount) * time.Second)
			nextAttemptAt = &next
		}
	}

	err = db.UpdateWebhookDeliveryStatus(ctx, dw.dbConn, delivery.ID, status, attemptCount, nextAttemptAt)
	if err != nil {
		slog.Error("webhook worker: update delivery status failed", "delivery_id", delivery.ID, "error", err)
		return false
	}

	return status == "delivered"
}
