package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// StoreAuthNonce records a SEP-10 challenge nonce with its expiry. It prunes
// expired rows first so an unauthenticated GET /auth loop cannot grow the table
// without bound. Re-inserting an existing nonce refreshes its expiry.
func StoreAuthNonce(ctx context.Context, q Querier, nonce string, expiresAt time.Time) error {
	if q == nil {
		return fmt.Errorf("db: store auth nonce: querier is nil")
	}
	if nonce == "" {
		return fmt.Errorf("db: store auth nonce: nonce is empty")
	}
	if _, err := q.Exec(ctx, `DELETE FROM auth_nonces WHERE expires_at <= $1`, time.Now().UTC()); err != nil {
		return fmt.Errorf("db: prune expired auth nonces: %w", err)
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO auth_nonces (nonce, expires_at)
		VALUES ($1, $2)
		ON CONFLICT (nonce) DO UPDATE SET expires_at = EXCLUDED.expires_at`,
		nonce, expiresAt.UTC()); err != nil {
		return fmt.Errorf("db: store auth nonce: %w", err)
	}
	return nil
}

// ConsumeAuthNonce atomically removes nonce and reports whether it existed and
// had not expired. DELETE ... RETURNING means two concurrent redemptions of the
// same signed challenge cannot both succeed.
func ConsumeAuthNonce(ctx context.Context, q Querier, nonce string) (bool, error) {
	if q == nil {
		return false, fmt.Errorf("db: consume auth nonce: querier is nil")
	}
	var expiresAt time.Time
	err := q.QueryRow(ctx, `
		DELETE FROM auth_nonces WHERE nonce = $1 RETURNING expires_at`, nonce).Scan(&expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("db: consume auth nonce: %w", err)
	}
	return time.Now().Before(expiresAt), nil
}
