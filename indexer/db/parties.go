package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type DbParty struct {
	Address          string  `json:"address"`
	Role             *string `json:"role"`
	Verified         bool    `json:"verified"`
	Revoked          bool    `json:"revoked"`
	RegisteredAt     *int64  `json:"registeredAt"`
	VerifiedAt       *int64  `json:"verifiedAt"`
	RevokedAt        *int64  `json:"revokedAt"`
	ReinstatedAt     *int64  `json:"reinstatedAt"`
	ProfileUpdatedAt *int64  `json:"profileUpdatedAt"`
	UpdatedAt        int64   `json:"updatedAt"`
}

func UpsertPartyRegistration(ctx context.Context, q Querier, address, role string, at int64) error {
	if address == "" {
		return fmt.Errorf("queries: upsert party registration: empty address")
	}
	if role != "issuer" && role != "buyer" {
		return fmt.Errorf("queries: upsert party registration: invalid role %q", role)
	}
	const query = `
		INSERT INTO parties (address, role, verified, revoked, registered_at, updated_at)
		VALUES ($1, $2, FALSE, FALSE, $3, $3)
		ON CONFLICT (address) DO UPDATE SET
			role = EXCLUDED.role,
			verified = CASE WHEN EXCLUDED.updated_at > parties.updated_at THEN FALSE ELSE parties.verified END,
			revoked = CASE WHEN EXCLUDED.updated_at > parties.updated_at THEN FALSE ELSE parties.revoked END,
			registered_at = COALESCE(parties.registered_at, EXCLUDED.registered_at),
			updated_at = GREATEST(parties.updated_at, EXCLUDED.updated_at)
	`
	if _, err := q.Exec(ctx, query, address, role, at); err != nil {
		return fmt.Errorf("queries: upsert party registration: %w", err)
	}
	return nil
}

func UpsertPartyVerification(ctx context.Context, q Querier, address string, verified bool, at int64) error {
	if address == "" {
		return fmt.Errorf("queries: upsert party verification: empty address")
	}
	var verifiedAt *int64
	if verified {
		verifiedAt = &at
	}
	const query = `
		INSERT INTO parties (address, verified, revoked, verified_at, updated_at)
		VALUES ($1, $2, FALSE, $3, $4)
		ON CONFLICT (address) DO UPDATE SET
			verified = EXCLUDED.verified,
			verified_at = CASE WHEN EXCLUDED.verified THEN EXCLUDED.verified_at ELSE NULL END,
			updated_at = GREATEST(parties.updated_at, EXCLUDED.updated_at)
	`
	if _, err := q.Exec(ctx, query, address, verified, verifiedAt, at); err != nil {
		return fmt.Errorf("queries: upsert party verification: %w", err)
	}
	return nil
}

func UpsertPartyRevoked(ctx context.Context, q Querier, address string, at int64) error {
	if address == "" {
		return fmt.Errorf("queries: upsert party revoked: empty address")
	}
	const query = `
		INSERT INTO parties (address, verified, revoked, revoked_at, updated_at)
		VALUES ($1, FALSE, TRUE, $2, $2)
		ON CONFLICT (address) DO UPDATE SET
			verified = FALSE,
			revoked = TRUE,
			verified_at = NULL,
			revoked_at = EXCLUDED.revoked_at,
			updated_at = GREATEST(parties.updated_at, EXCLUDED.updated_at)
	`
	if _, err := q.Exec(ctx, query, address, at); err != nil {
		return fmt.Errorf("queries: upsert party revoked: %w", err)
	}
	return nil
}

func UpsertPartyReinstated(ctx context.Context, q Querier, address string, at int64) error {
	if address == "" {
		return fmt.Errorf("queries: upsert party reinstated: empty address")
	}
	const query = `
		INSERT INTO parties (address, verified, revoked, verified_at, reinstated_at, updated_at)
		VALUES ($1, TRUE, FALSE, $2, $2, $2)
		ON CONFLICT (address) DO UPDATE SET
			verified = TRUE,
			revoked = FALSE,
			verified_at = EXCLUDED.verified_at,
			reinstated_at = EXCLUDED.reinstated_at,
			updated_at = GREATEST(parties.updated_at, EXCLUDED.updated_at)
	`
	if _, err := q.Exec(ctx, query, address, at); err != nil {
		return fmt.Errorf("queries: upsert party reinstated: %w", err)
	}
	return nil
}

func UpsertPartyProfileUpdated(ctx context.Context, q Querier, address string, at int64) error {
	if address == "" {
		return fmt.Errorf("queries: upsert party profile updated: empty address")
	}
	const query = `
		INSERT INTO parties (address, verified, revoked, profile_updated_at, updated_at)
		VALUES ($1, FALSE, FALSE, $2, $2)
		ON CONFLICT (address) DO UPDATE SET
			profile_updated_at = EXCLUDED.profile_updated_at,
			updated_at = GREATEST(parties.updated_at, EXCLUDED.updated_at)
	`
	if _, err := q.Exec(ctx, query, address, at); err != nil {
		return fmt.Errorf("queries: upsert party profile updated: %w", err)
	}
	return nil
}

func GetParty(ctx context.Context, q Querier, address string) (*DbParty, error) {
	const query = `
		SELECT address, role, verified, revoked, registered_at, verified_at, revoked_at, reinstated_at, profile_updated_at, updated_at
		FROM parties
		WHERE address = $1
	`
	var p DbParty
	err := q.QueryRow(ctx, query, address).Scan(
		&p.Address, &p.Role, &p.Verified, &p.Revoked,
		&p.RegisteredAt, &p.VerifiedAt, &p.RevokedAt,
		&p.ReinstatedAt, &p.ProfileUpdatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("queries: get party: %w", err)
	}
	return &p, nil
}
