// Package auth implements the indexer's SEP-10 style wallet authentication: it
// builds and verifies the signed challenge transaction and mints the session
// JWT. It is independent of HTTP transport.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"

	"trusttrove/indexer/db"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/txnbuild"
)

// ChallengeOperationName is the ManageData key that identifies a TrusTrove
// authentication challenge.
const ChallengeOperationName = "trusttrove auth"

// challengeTTL is how long a generated challenge may be redeemed. It matches
// the transaction's timebounds.
const challengeTTL = 15 * time.Minute

// Stable failure classes returned by VerifyChallenge. The HTTP layer maps
// these to fixed client-facing messages instead of exposing library error
// text, while the wrapped detail stays available to server-side logs (#1433).
var (
	ErrMalformedChallenge = errors.New("malformed challenge transaction")
	ErrExpiredChallenge   = errors.New("challenge has expired")
	ErrBadSignature       = errors.New("invalid challenge signature")
	ErrNonceReplayed      = errors.New("challenge nonce is invalid, expired, or already used")
)

// NonceStore remembers challenge nonces until they are redeemed. A nonce is
// single-use: VerifyChallenge consumes it, so replaying a signed challenge is
// rejected even while its timebounds are still valid (#1079). Implementations
// must make Consume atomic so two concurrent redemptions cannot both succeed.
type NonceStore interface {
	Put(ctx context.Context, nonce string, expiresAt time.Time) error
	Consume(ctx context.Context, nonce string) (bool, error)
}

// MemoryNonceStore is a process-local store. It is the default for a single
// instance and for tests without a database.
type MemoryNonceStore struct {
	mu      sync.Mutex
	expires map[string]time.Time
}

// NewMemoryNonceStore returns an empty in-memory nonce store.
func NewMemoryNonceStore() *MemoryNonceStore {
	return &MemoryNonceStore{expires: make(map[string]time.Time)}
}

// Put records a freshly issued nonce, pruning entries that have already
// expired so an unauthenticated GET /auth loop cannot grow the map without
// bound.
func (s *MemoryNonceStore) Put(_ context.Context, nonce string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for n, exp := range s.expires {
		if !now.Before(exp) {
			delete(s.expires, n)
		}
	}
	s.expires[nonce] = expiresAt
	return nil
}

// Consume removes nonce and reports whether it was known and unexpired. The
// delete and the lookup happen under one lock, so two concurrent submissions
// of the same signed challenge cannot both succeed.
func (s *MemoryNonceStore) Consume(_ context.Context, nonce string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	expiresAt, ok := s.expires[nonce]
	if !ok {
		return false, nil
	}
	delete(s.expires, nonce)
	return time.Now().Before(expiresAt), nil
}

// PostgresNonceStore shares challenge nonces through the auth_nonces table so
// several API instances behind a load balancer can issue and redeem the same
// challenge, and challenges survive a restart (#1432).
type PostgresNonceStore struct {
	q db.Querier
}

// NewPostgresNonceStore returns a shared nonce store backed by q.
func NewPostgresNonceStore(q db.Querier) *PostgresNonceStore {
	return &PostgresNonceStore{q: q}
}

// Put records nonce and its expiry.
func (s *PostgresNonceStore) Put(ctx context.Context, nonce string, expiresAt time.Time) error {
	return db.StoreAuthNonce(ctx, s.q, nonce, expiresAt)
}

// Consume atomically removes nonce and reports whether it existed and had not
// expired.
func (s *PostgresNonceStore) Consume(ctx context.Context, nonce string) (bool, error) {
	return db.ConsumeAuthNonce(ctx, s.q, nonce)
}

var (
	defaultNonceStoreMu sync.RWMutex
	defaultNonceStore   NonceStore = NewMemoryNonceStore()
)

// SetNonceStore replaces the store used by GenerateChallenge and
// VerifyChallenge. It is intended for startup wiring and tests.
func SetNonceStore(store NonceStore) {
	if store == nil {
		return
	}
	defaultNonceStoreMu.Lock()
	defaultNonceStore = store
	defaultNonceStoreMu.Unlock()
}

func currentNonceStore() NonceStore {
	defaultNonceStoreMu.RLock()
	defer defaultNonceStoreMu.RUnlock()
	return defaultNonceStore
}

// DefaultNonceStore returns the process-wide nonce store.
func DefaultNonceStore() NonceStore {
	return currentNonceStore()
}

// GenerateChallenge constructs and signs a SEP-10 challenge transaction using
// the process-wide nonce store.
func GenerateChallenge(serverKP *keypair.Full, clientAddr string, passphrase string) (string, error) {
	return GenerateChallengeWithStore(context.Background(), currentNonceStore(), serverKP, clientAddr, passphrase)
}

// GenerateChallengeWithStore constructs and signs a SEP-10 challenge
// transaction and records its nonce in store.
func GenerateChallengeWithStore(ctx context.Context, store NonceStore, serverKP *keypair.Full, clientAddr string, passphrase string) (string, error) {
	nonce := make([]byte, 48)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	nonceStr := base64.StdEncoding.EncodeToString(nonce)
	expiresAt := time.Now().Add(challengeTTL)

	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount: &txnbuild.SimpleAccount{
			AccountID: serverKP.Address(),
			Sequence:  0,
		},
		IncrementSequenceNum: false,
		BaseFee:              txnbuild.MinBaseFee,
		Preconditions: txnbuild.Preconditions{
			TimeBounds: txnbuild.NewTimebounds(time.Now().Unix(), expiresAt.Unix()),
		},
		Operations: []txnbuild.Operation{
			&txnbuild.ManageData{
				SourceAccount: clientAddr,
				Name:          ChallengeOperationName,
				Value:         []byte(nonceStr[:64]),
			},
		},
	})
	if err != nil {
		return "", err
	}

	tx, err = tx.Sign(passphrase, serverKP)
	if err != nil {
		return "", err
	}

	signed, err := tx.Base64()
	if err != nil {
		return "", err
	}

	if store == nil {
		return "", errors.New("nonce store is nil")
	}
	// Only remember the nonce once the challenge is actually issuable, so a
	// signing failure does not leave an unreachable entry behind.
	if err := store.Put(ctx, nonceStr[:64], expiresAt); err != nil {
		return "", fmt.Errorf("store challenge nonce: %w", err)
	}
	return signed, nil
}

// VerifyChallenge parses the signed transaction and checks the server and
// client signatures using the process-wide nonce store.
func VerifyChallenge(signedXDR string, serverKP *keypair.Full, passphrase string) (string, error) {
	return VerifyChallengeWithStore(context.Background(), currentNonceStore(), signedXDR, serverKP, passphrase)
}

// VerifyChallengeWithStore parses the signed transaction, checks the server
// and client signatures, and consumes the challenge nonce from store.
func VerifyChallengeWithStore(ctx context.Context, store NonceStore, signedXDR string, serverKP *keypair.Full, passphrase string) (string, error) {
	genericTx, err := txnbuild.TransactionFromXDR(signedXDR)
	if err != nil {
		return "", fmt.Errorf("%w: failed to parse XDR: %v", ErrMalformedChallenge, err)
	}

	tx, ok := genericTx.Transaction()
	if !ok {
		return "", fmt.Errorf("%w: invalid transaction type", ErrMalformedChallenge)
	}

	srcAcc := tx.SourceAccount()
	if srcAcc.AccountID != serverKP.Address() {
		return "", fmt.Errorf("%w: invalid server source account", ErrMalformedChallenge)
	}

	if len(tx.Operations()) != 1 {
		return "", fmt.Errorf("%w: must contain exactly one operation", ErrMalformedChallenge)
	}

	op, ok := tx.Operations()[0].(*txnbuild.ManageData)
	if !ok {
		return "", fmt.Errorf("%w: operation must be ManageData", ErrMalformedChallenge)
	}

	clientAddr := op.SourceAccount
	if clientAddr == "" {
		return "", fmt.Errorf("%w: client source account is empty", ErrMalformedChallenge)
	}

	if op.Name != ChallengeOperationName {
		return "", fmt.Errorf("%w: invalid operation name: %s", ErrMalformedChallenge, op.Name)
	}

	nonce := string(op.Value)
	if nonce == "" {
		return "", fmt.Errorf("%w: challenge nonce is missing", ErrMalformedChallenge)
	}

	tb := tx.Timebounds()
	if tb.MaxTime == 0 {
		return "", fmt.Errorf("%w: timebounds must be set", ErrMalformedChallenge)
	}
	now := time.Now().Unix()
	if now < tb.MinTime || now > tb.MaxTime {
		return "", fmt.Errorf("%w: challenge has expired or is not yet valid", ErrExpiredChallenge)
	}

	txHash, err := tx.Hash(passphrase)
	if err != nil {
		return "", fmt.Errorf("failed to get transaction hash: %w", err)
	}

	signatures := tx.Signatures()
	serverSigned := false
	clientSigned := false

	for _, sig := range signatures {
		serverKPCheck, _ := keypair.Parse(serverKP.Address())
		if err := serverKPCheck.Verify(txHash[:], sig.Signature); err == nil {
			serverSigned = true
			continue
		}

		clientKP, err := keypair.Parse(clientAddr)
		if err != nil {
			continue
		}
		if err := clientKP.Verify(txHash[:], sig.Signature); err == nil {
			clientSigned = true
		}
	}

	if !serverSigned {
		return "", fmt.Errorf("%w: missing server signature", ErrBadSignature)
	}
	if !clientSigned {
		return "", fmt.Errorf("%w: missing client signature", ErrBadSignature)
	}

	if store == nil {
		return "", errors.New("nonce store is nil")
	}
	// Consume only after every other check passed: an invalid submission must
	// not be able to burn a legitimate challenge's nonce. Consume is atomic,
	// so two simultaneous redemptions of the same challenge yield one JWT.
	consumed, err := store.Consume(ctx, nonce)
	if err != nil {
		return "", fmt.Errorf("consume challenge nonce: %w", err)
	}
	if !consumed {
		return "", ErrNonceReplayed
	}

	return clientAddr, nil
}

// GenerateJWT creates a JWT token signed by the server's secret
func GenerateJWT(address string, jwtSecret string, expiryHours int) (string, error) {
	claims := jwt.MapClaims{
		"sub": address,
		"exp": time.Now().Add(time.Duration(expiryHours) * time.Hour).Unix(),
		"iat": time.Now().Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(jwtSecret))
}
