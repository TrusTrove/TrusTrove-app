package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"trusttrove/indexer/db"

	"github.com/stellar/go-stellar-sdk/keypair"
)

func TestMemoryNonceStore_PutConsumeReplay(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryNonceStore()

	if err := store.Put(ctx, "nonce-1", time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	ok, err := store.Consume(ctx, "nonce-1")
	if err != nil || !ok {
		t.Fatalf("first Consume = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = store.Consume(ctx, "nonce-1")
	if err != nil {
		t.Fatalf("second Consume error: %v", err)
	}
	if ok {
		t.Fatal("replayed nonce was accepted")
	}
}

func TestMemoryNonceStore_ExpiredNonceRejected(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryNonceStore()

	if err := store.Put(ctx, "expired", time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	ok, err := store.Consume(ctx, "expired")
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if ok {
		t.Fatal("expired nonce was accepted")
	}
}

func TestVerifyChallenge_UsesInjectedStore(t *testing.T) {
	ctx := context.Background()
	serverKP, _ := keypair.Random()
	clientKP, _ := keypair.Random()

	store := NewMemoryNonceStore()
	challenge, err := GenerateChallengeWithStore(ctx, store, serverKP, clientKP.Address(), testNetworkPassphrase)
	if err != nil {
		t.Fatalf("generate challenge: %v", err)
	}
	signed := signChallengeAs(t, challenge, clientKP)

	got, err := VerifyChallengeWithStore(ctx, store, signed, serverKP, testNetworkPassphrase)
	if err != nil {
		t.Fatalf("verify challenge: %v", err)
	}
	if got != clientKP.Address() {
		t.Errorf("client address = %q, want %q", got, clientKP.Address())
	}
	if _, err := VerifyChallengeWithStore(ctx, store, signed, serverKP, testNetworkPassphrase); !errors.Is(err, ErrNonceReplayed) {
		t.Fatalf("replay error = %v, want ErrNonceReplayed", err)
	}
}

func TestPostgresNonceStore_NilQuerierReturnsError(t *testing.T) {
	ctx := context.Background()
	store := NewPostgresNonceStore(nil)
	if err := store.Put(ctx, "nonce", time.Now().Add(time.Minute)); err == nil {
		t.Fatal("Put with nil querier: expected error")
	}
	if _, err := store.Consume(ctx, "nonce"); err == nil {
		t.Fatal("Consume with nil querier: expected error")
	}
}

// TestPostgresNonceStore_SharedAcrossInstances proves the acceptance criterion
// for #1432: a challenge issued by one store instance can be verified by
// another instance that shares the same database.
func TestPostgresNonceStore_SharedAcrossInstances(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set - skipping shared nonce DB test")
	}

	origDir := os.Getenv("INDEXER_MIGRATIONS_DIR")
	t.Setenv("INDEXER_MIGRATIONS_DIR", "../db/migrations")
	t.Cleanup(func() {
		if origDir == "" {
			_ = os.Unsetenv("INDEXER_MIGRATIONS_DIR")
		} else {
			_ = os.Setenv("INDEXER_MIGRATIONS_DIR", origDir)
		}
	})

	ctx := context.Background()
	if err := db.InitDB(ctx, dbURL); err != nil {
		t.Fatalf("init test DB: %v", err)
	}
	t.Cleanup(func() {
		if db.Pool != nil {
			db.Pool.Close()
		}
	})

	storeA := NewPostgresNonceStore(db.Pool)
	storeB := NewPostgresNonceStore(db.Pool)

	serverKP, _ := keypair.Random()
	clientKP, _ := keypair.Random()

	challenge, err := GenerateChallengeWithStore(ctx, storeA, serverKP, clientKP.Address(), testNetworkPassphrase)
	if err != nil {
		t.Fatalf("generate challenge via instance A: %v", err)
	}
	signed := signChallengeAs(t, challenge, clientKP)

	got, err := VerifyChallengeWithStore(ctx, storeB, signed, serverKP, testNetworkPassphrase)
	if err != nil {
		t.Fatalf("verify challenge via instance B: %v", err)
	}
	if got != clientKP.Address() {
		t.Errorf("client address = %q, want %q", got, clientKP.Address())
	}

	if _, err := VerifyChallengeWithStore(ctx, storeB, signed, serverKP, testNetworkPassphrase); !errors.Is(err, ErrNonceReplayed) {
		t.Fatalf("replayed challenge error = %v, want ErrNonceReplayed", err)
	}
}
