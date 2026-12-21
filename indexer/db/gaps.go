package db

import (
	"context"
	"fmt"
)

type LedgerRange struct {
	FromLedger int64 `json:"fromLedger"`
	ToLedger   int64 `json:"toLedger"`
}

type LedgerGap struct {
	FromLedger int64 `json:"fromLedger"`
	ToLedger   int64 `json:"toLedger"`
}

// RecordProcessedRange inserts or merges a successfully processed ledger range.
func RecordProcessedRange(ctx context.Context, fromLedger, toLedger int64) error {
	if Pool == nil {
		return fmt.Errorf("database pool not initialized")
	}
	if fromLedger > toLedger {
		return fmt.Errorf("invalid range: from_ledger %d > to_ledger %d", fromLedger, toLedger)
	}
	_, err := Pool.Exec(ctx, `
		INSERT INTO processed_ledger_ranges (from_ledger, to_ledger)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING
	`, fromLedger, toLedger)
	return err
}

// GetProcessedRanges returns all recorded processed ledger ranges ordered by from_ledger.
func GetProcessedRanges(ctx context.Context) ([]LedgerRange, error) {
	if Pool == nil {
		return nil, fmt.Errorf("database pool not initialized")
	}
	rows, err := Pool.Query(ctx, `
		SELECT from_ledger, to_ledger
		FROM processed_ledger_ranges
		ORDER BY from_ledger ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ranges []LedgerRange
	for rows.Next() {
		var r LedgerRange
		if err := rows.Scan(&r.FromLedger, &r.ToLedger); err != nil {
			return nil, err
		}
		ranges = append(ranges, r)
	}
	return ranges, rows.Err()
}

// GetLedgerGaps detects gaps between processed ledger ranges.
func GetLedgerGaps(ctx context.Context) ([]LedgerGap, error) {
	ranges, err := GetProcessedRanges(ctx)
	if err != nil {
		return nil, err
	}
	if len(ranges) < 2 {
		return []LedgerGap{}, nil
	}

	var gaps []LedgerGap
	for i := 0; i < len(ranges)-1; i++ {
		currEnd := ranges[i].ToLedger
		nextStart := ranges[i+1].FromLedger
		if nextStart > currEnd+1 {
			gaps = append(gaps, LedgerGap{
				FromLedger: currEnd + 1,
				ToLedger:   nextStart - 1,
			})
		}
	}
	return gaps, nil
}

// GetGapCount returns the number of currently detected ledger gaps.
func GetGapCount(ctx context.Context) (int, error) {
	gaps, err := GetLedgerGaps(ctx)
	if err != nil {
		return 0, err
	}
	return len(gaps), nil
}

// ClearGap removes or merges processed ranges that cover the specified backfill range, clearing gaps.
func ClearGap(ctx context.Context, fromLedger, toLedger int64) error {
	if Pool == nil {
		return fmt.Errorf("database pool not initialized")
	}
	// Record the successfully backfilled range
	err := RecordProcessedRange(ctx, fromLedger, toLedger)
	if err != nil {
		return err
	}
	// Optionally optimize/merge overlapping or contiguous ranges in processed_ledger_ranges
	_, err = Pool.Exec(ctx, `
		DELETE FROM processed_ledger_ranges
		WHERE from_ledger >= $1 AND to_ledger <= $2
	`, fromLedger, toLedger)
	if err != nil {
		return err
	}
	return RecordProcessedRange(ctx, fromLedger, toLedger)
}
