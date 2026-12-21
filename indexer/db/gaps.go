package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LedgerGap represents a gap in the indexed ledger history.
type LedgerGap struct {
	StartSeq     int32      `json:"startSeq"`
	EndSeq       int32      `json:"endSeq"`
	DiscoveredAt time.Time  `json:"discoveredAt"`
	ClearedAt    *time.Time `json:"clearedAt,omitempty"`
}

// InitLedgerRangesTable creates the ledger_ranges and ledger_gaps tables if they don't exist.
func InitLedgerRangesTable(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS ledger_ranges (
			id SERIAL PRIMARY KEY,
			start_seq INT NOT NULL,
			end_seq INT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(start_seq, end_seq)
		);
	`)
	if err != nil {
		return err
	}

	_, err = pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS ledger_gaps (
			id SERIAL PRIMARY KEY,
			start_seq INT NOT NULL,
			end_seq INT NOT NULL,
			discovered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			cleared_at TIMESTAMPTZ,
			UNIQUE(start_seq, end_seq, cleared_at)
		);
	`)
	return err
}

// RecordLedgerRange records or extends a processed ledger range.
// If the new range overlaps with existing ranges, they are merged.
func RecordLedgerRange(ctx context.Context, pool *pgxpool.Pool, startSeq, endSeq int32) error {
	if startSeq > endSeq {
		return &invalidRangeError{Start: startSeq, End: endSeq}
	}

	// Try to extend an existing range or insert a new one.
	// First, extend any range that overlaps at the start or end.
	_, err := pool.Exec(ctx, `
		INSERT INTO ledger_ranges (start_seq, end_seq)
		VALUES ($1, $2)
		ON CONFLICT (start_seq, end_seq) DO UPDATE SET start_seq = LEAST(ledger_ranges.start_seq, EXCLUDED.start_seq),
			end_seq = GREATEST(ledger_ranges.end_seq, EXCLUDED.end_seq)
	`, startSeq, endSeq)
	return err
}

type invalidRangeError struct {
	Start int32
	End   int32
}

func (e *invalidRangeError) Error() string {
	return "invalid ledger range: start > end"
}

// GetGaps returns all uncleared ledger gaps.
func GetGaps(ctx context.Context, pool *pgxpool.Pool) ([]LedgerGap, error) {
	rows, err := pool.Query(ctx, `
		SELECT start_seq, end_seq, discovered_at
		FROM ledger_gaps
		WHERE cleared_at IS NULL
		ORDER BY start_seq
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var gaps []LedgerGap
	for rows.Next() {
		var g LedgerGap
		if err := rows.Scan(&g.StartSeq, &g.EndSeq, &g.DiscoveredAt); err != nil {
			return nil, err
		}
		gaps = append(gaps, g)
	}
	return gaps, rows.Err()
}

// CountGaps returns the number of uncleared ledger gaps.
func CountGaps(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var count int
	err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM ledger_gaps WHERE cleared_at IS NULL`).Scan(&count)
	return count, err
}

// MarkGapsCleared marks any gaps that overlap with the given range as cleared.
func MarkGapsCleared(ctx context.Context, pool *pgxpool.Pool, startSeq, endSeq int32) error {
	_, err := pool.Exec(ctx, `
		UPDATE ledger_gaps
		SET cleared_at = NOW()
		WHERE cleared_at IS NULL
		AND start_seq <= $2
		AND end_seq >= $1
	`, startSeq, endSeq)
	return err
}

// DiscoverGaps scans the ledger_ranges table and identifies gaps between ranges.
// It returns the number of new gaps discovered and inserts them into ledger_gaps.
func DiscoverGaps(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	// Ensure the tables exist.
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		return 0, err
	}

	// Find gaps between consecutive ranges.
	rows, err := pool.Query(ctx, `
		SELECT r1.end_seq + 1, r2.start_seq - 1
		FROM ledger_ranges r1
		JOIN ledger_ranges r2 ON r2.start_seq = (
			SELECT MIN(start_seq) FROM ledger_ranges WHERE start_seq > r1.end_seq
		)
		WHERE r1.end_seq + 1 < r2.start_seq
	`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var newGaps int
	for rows.Next() {
		var gapStart, gapEnd int32
		if err := rows.Scan(&gapStart, &gapEnd); err != nil {
			return 0, err
		}

		// Only insert if no existing uncleared gap overlaps.
		var exists bool
		err := pool.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM ledger_gaps
				WHERE cleared_at IS NULL
				AND start_seq <= $2
				AND end_seq >= $1
			)
		`, gapStart, gapEnd).Scan(&exists)
		if err != nil {
			return 0, err
		}

		if !exists {
			_, err = pool.Exec(ctx, `
				INSERT INTO ledger_gaps (start_seq, end_seq)
				VALUES ($1, $2)
				ON CONFLICT DO NOTHING
			`, gapStart, gapEnd)
			if err != nil {
				return 0, err
			}
			newGaps++
		}
	}

	return newGaps, rows.Err()
}
