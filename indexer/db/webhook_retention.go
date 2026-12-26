package db

import (
	"context"
	"fmt"
)

// WebhookRetentionResult reports how many terminal delivery-attempt rows a
// retention run removed, split by terminal status.
type WebhookRetentionResult struct {
	Delivered  int64 `json:"delivered"`
	DeadLetter int64 `json:"dead_letter"`
}

// Total is the number of rows removed.
func (r WebhookRetentionResult) Total() int64 { return r.Delivered + r.DeadLetter }

// PruneTerminalWebhookDeliveries deletes webhook_deliveries rows that reached a
// terminal state ('delivered' or 'dead_letter') and were last updated more than
// olderThanDays days ago. Pending rows (including ones scheduled for retry or
// currently claimed) and webhook_subscriptions are never touched. A
// non-positive olderThanDays is rejected so a misconfiguration cannot wipe
// recent history.
func PruneTerminalWebhookDeliveries(ctx context.Context, olderThanDays int) (WebhookRetentionResult, error) {
	var res WebhookRetentionResult
	if olderThanDays <= 0 {
		return res, fmt.Errorf("db: prune webhook deliveries: retention days must be positive, got %d", olderThanDays)
	}
	if Pool == nil {
		return res, fmt.Errorf("db: prune webhook deliveries: database pool not initialized")
	}
	err := Pool.QueryRow(ctx, `
		WITH removed AS (
			DELETE FROM webhook_deliveries
			WHERE status IN ('delivered', 'dead_letter')
			  AND updated_at < CURRENT_TIMESTAMP - make_interval(days => $1::int)
			RETURNING status
		)
		SELECT
			COUNT(*) FILTER (WHERE status = 'delivered'),
			COUNT(*) FILTER (WHERE status = 'dead_letter')
		FROM removed`, olderThanDays).Scan(&res.Delivered, &res.DeadLetter)
	if err != nil {
		return WebhookRetentionResult{}, fmt.Errorf("db: prune webhook deliveries: %w", err)
	}
	return res, nil
}

// GetOldestPendingWebhookDeliveryAgeSeconds returns how long the oldest due,
// still-pending webhook delivery has been waiting, in seconds. It returns 0
// when nothing is waiting.
func GetOldestPendingWebhookDeliveryAgeSeconds(ctx context.Context) (int64, error) {
	if Pool == nil {
		return 0, nil
	}
	var age int64
	err := Pool.QueryRow(ctx, `
		SELECT COALESCE(
			FLOOR(EXTRACT(EPOCH FROM (CURRENT_TIMESTAMP - MIN(next_attempt_at))))::BIGINT, 0)
		FROM webhook_deliveries
		WHERE status = 'pending' AND next_attempt_at <= CURRENT_TIMESTAMP`).Scan(&age)
	if err != nil {
		return 0, fmt.Errorf("db: oldest pending webhook delivery age: %w", err)
	}
	if age < 0 {
		age = 0
	}
	return age, nil
}
