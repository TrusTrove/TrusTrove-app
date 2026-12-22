package db

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
)


type WebhookSubscription struct {
	ID              uuid.UUID `json:"id" db:"id"`
	UserAddress     string    `json:"user_address" db:"user_address"`
	URL             string    `json:"url" db:"url"`
	Secret          string    `json:"secret,omitempty" db:"secret"`
	OrderedDelivery bool      `json:"ordered_delivery" db:"ordered_delivery"`
	CreatedAt       time.Time `json:"created_at" db:"created_at"`
}

type WebhookDelivery struct {
	ID            int64      `json:"id" db:"id"`
	SubscriptionID uuid.UUID `json:"subscription_id" db:"subscription_id"`
	EventID       int64      `json:"event_id" db:"event_id"`
	Status        string     `json:"status" db:"status"`
	AttemptCount  int        `json:"attempt_count" db:"attempt_count"`
	NextAttemptAt *time.Time `json:"next_attempt_at" db:"next_attempt_at"`
	CreatedAt     time.Time  `json:"created_at" db:"created_at"`
}
// WebhookSubscription and WebhookDelivery types are defined in webhooks.go
// WebhookSubscription and WebhookDelivery types are defined in webhooks.go
func CreateWebhookSubscription(ctx context.Context, dbConn *sql.DB, userAddress, url, secret string, orderedDelivery bool) (*WebhookSubscription, error) {
	sub := &WebhookSubscription{
		ID:              uuid.New(),
		UserAddress:     userAddress,
		URL:             url,
		Secret:          secret,
		OrderedDelivery: orderedDelivery,
		CreatedAt:       time.Now(),
	}

	query := `INSERT INTO webhook_subscriptions (id, user_address, url, secret, ordered_delivery, created_at) VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := dbConn.ExecContext(ctx, query, sub.ID, sub.UserAddress, sub.URL, sub.Secret, sub.OrderedDelivery, sub.CreatedAt)
	if err != nil {
		return nil, err
	}
	return sub, nil
}

func GetWebhookSubscriptionsByUser(ctx context.Context, dbConn *sql.DB, userAddress string) ([]WebhookSubscription, error) {
	query := `SELECT id, user_address, url, secret, ordered_delivery, created_at FROM webhook_subscriptions WHERE user_address = $1 ORDER BY created_at DESC`
	rows, err := dbConn.QueryContext(ctx, query, userAddress)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subs []WebhookSubscription
	for rows.Next() {
		var s WebhookSubscription
		if err := rows.Scan(&s.ID, &s.UserAddress, &s.URL, &s.Secret, &s.OrderedDelivery, &s.CreatedAt); err != nil {
			return nil, err
		}
		subs = append(subs, s)
	}
	return subs, rows.Err()
}

func ListWebhookSubscriptions(ctx context.Context, dbConn *sql.DB) ([]WebhookSubscription, error) {
	query := `SELECT id, user_address, url, secret, ordered_delivery, created_at FROM webhook_subscriptions ORDER BY created_at DESC`
	rows, err := dbConn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subs []WebhookSubscription
	for rows.Next() {
		var s WebhookSubscription
		if err := rows.Scan(&s.ID, &s.UserAddress, &s.URL, &s.Secret, &s.OrderedDelivery, &s.CreatedAt); err != nil {
			return nil, err
		}
		subs = append(subs, s)
	}
	return subs, rows.Err()
}

func GetWebhookSubscriptionByID(ctx context.Context, dbConn *sql.DB, id uuid.UUID) (*WebhookSubscription, error) {
	query := `SELECT id, user_address, url, secret, ordered_delivery, created_at FROM webhook_subscriptions WHERE id = $1`
	var s WebhookSubscription
	err := dbConn.QueryRowContext(ctx, query, id).Scan(&s.ID, &s.UserAddress, &s.URL, &s.Secret, &s.OrderedDelivery, &s.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func DeleteWebhookSubscription(ctx context.Context, dbConn *sql.DB, id uuid.UUID, userAddress string) (bool, error) {
	query := `DELETE FROM webhook_subscriptions WHERE id = $1 AND user_address = $2`
	result, err := dbConn.ExecContext(ctx, query, id, userAddress)
	if err != nil {
		return false, err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rowsAffected > 0, nil
}

func GetPendingDeliveriesForSubscription(ctx context.Context, dbConn *sql.DB, subscriptionID uuid.UUID, ordered bool) ([]WebhookDelivery, error) {
	var query string
	if ordered {
		query = `SELECT id, subscription_id, event_id, status, attempt_count, next_attempt_at, created_at FROM webhook_deliveries WHERE subscription_id = $1 AND (status = 'pending' AND (next_attempt_at IS NULL OR next_attempt_at <= NOW())) ORDER BY event_id ASC LIMIT 1`
	} else {
		query = `SELECT id, subscription_id, event_id, status, attempt_count, next_attempt_at, created_at FROM webhook_deliveries WHERE subscription_id = $1 AND (status = 'pending' AND (next_attempt_at IS NULL OR next_attempt_at <= NOW())) ORDER BY event_id ASC`
	}
	rows, err := dbConn.QueryContext(ctx, query, subscriptionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deliveries []WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.SubscriptionID, &d.EventID, &d.Status, &d.AttemptCount, &d.NextAttemptAt, &d.CreatedAt); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

func UpdateWebhookDeliveryStatus(ctx context.Context, dbConn *sql.DB, deliveryID int64, status string, attemptCount int, nextAttemptAt *time.Time) error {
	query := `UPDATE webhook_deliveries SET status = $1, attempt_count = $2, next_attempt_at = $3 WHERE id = $4`
	_, err := dbConn.ExecContext(ctx, query, status, attemptCount, nextAttemptAt, deliveryID)
	return err
}
