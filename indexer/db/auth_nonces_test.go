package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestAuthNonce_StoreAndConsume(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	nonce := fmt.Sprintf("auth-nonce-test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(context.Background(), `DELETE FROM auth_nonces WHERE nonce = $1`, nonce)
		}
	})

	if err := StoreAuthNonce(ctx, Pool, nonce, time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("StoreAuthNonce: %v", err)
	}

	ok, err := ConsumeAuthNonce(ctx, Pool, nonce)
	if err != nil {
		t.Fatalf("ConsumeAuthNonce first: %v", err)
	}
	if !ok {
		t.Fatal("first ConsumeAuthNonce = false, want true")
	}

	ok, err = ConsumeAuthNonce(ctx, Pool, nonce)
	if err != nil {
		t.Fatalf("ConsumeAuthNonce replay: %v", err)
	}
	if ok {
		t.Fatal("replayed nonce was accepted")
	}
}

func TestAuthNonce_ExpiredCannotBeConsumed(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	nonce := fmt.Sprintf("auth-nonce-expired-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(context.Background(), `DELETE FROM auth_nonces WHERE nonce = $1`, nonce)
		}
	})

	if err := StoreAuthNonce(ctx, Pool, nonce, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("StoreAuthNonce: %v", err)
	}
	ok, err := ConsumeAuthNonce(ctx, Pool, nonce)
	if err != nil {
		t.Fatalf("ConsumeAuthNonce: %v", err)
	}
	if ok {
		t.Fatal("expired nonce was accepted")
	}
}

func TestAuthNonce_StorePrunesExpiredRows(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()
	expired := fmt.Sprintf("auth-nonce-prune-old-%d", time.Now().UnixNano())
	fresh := fmt.Sprintf("auth-nonce-prune-new-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if Pool != nil {
			_, _ = Pool.Exec(context.Background(), `DELETE FROM auth_nonces WHERE nonce = ANY($1)`, []string{expired, fresh})
		}
	})

	if err := StoreAuthNonce(ctx, Pool, expired, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("StoreAuthNonce expired: %v", err)
	}
	if err := StoreAuthNonce(ctx, Pool, fresh, time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("StoreAuthNonce fresh: %v", err)
	}

	var count int
	if err := Pool.QueryRow(ctx, `SELECT COUNT(*) FROM auth_nonces WHERE nonce = $1`, expired).Scan(&count); err != nil {
		t.Fatalf("count expired nonce: %v", err)
	}
	if count != 0 {
		t.Errorf("expired nonce row count = %d, want 0 after pruning", count)
	}
}

func TestAuthNonce_RejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	if err := StoreAuthNonce(ctx, nil, "nonce", time.Now().Add(time.Minute)); err == nil {
		t.Fatal("StoreAuthNonce with nil querier: expected error")
	}
	if err := StoreAuthNonce(ctx, nil, "", time.Now().Add(time.Minute)); err == nil {
		t.Fatal("StoreAuthNonce with empty nonce: expected error")
	}
	if _, err := ConsumeAuthNonce(ctx, nil, "nonce"); err == nil {
		t.Fatal("ConsumeAuthNonce with nil querier: expected error")
	}
}
