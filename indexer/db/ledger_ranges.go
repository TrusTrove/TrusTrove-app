package db

import (
	"context"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
)

// LedgerRange is an inclusive span of ledgers the indexer has fully processed.
type LedgerRange struct {
	StartLedger int32 `json:"start_ledger"`
	EndLedger   int32 `json:"end_ledger"`
}

// LedgerGap is an inclusive span of ledgers that lies between two processed
// ranges and has not been indexed. It is cleared only when a range covering it
// is recorded, which happens after a successful backfill (issue #1270).
type LedgerGap struct {
	FromLedger int32 `json:"from_ledger"`
	ToLedger   int32 `json:"to_ledger"`
}

// MergeLedgerRanges returns ranges sorted by start with overlapping and
// directly adjacent ranges combined.
func MergeLedgerRanges(ranges []LedgerRange) []LedgerRange {
	if len(ranges) == 0 {
		return []LedgerRange{}
	}
	sorted := append([]LedgerRange(nil), ranges...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].StartLedger < sorted[j].StartLedger })

	merged := []LedgerRange{sorted[0]}
	for _, r := range sorted[1:] {
		last := &merged[len(merged)-1]
		if int64(r.StartLedger) <= int64(last.EndLedger)+1 {
			if r.EndLedger > last.EndLedger {
				last.EndLedger = r.EndLedger
			}
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// FindLedgerGaps returns the unprocessed spans between processed ranges. It is
// never nil so it encodes as an empty JSON array.
func FindLedgerGaps(ranges []LedgerRange) []LedgerGap {
	gaps := []LedgerGap{}
	merged := MergeLedgerRanges(ranges)
	for i := 1; i < len(merged); i++ {
		gaps = append(gaps, LedgerGap{
			FromLedger: merged[i-1].EndLedger + 1,
			ToLedger:   merged[i].StartLedger - 1,
		})
	}
	return gaps
}

// RecordLedgerRange marks the inclusive ledger span [start, end] as processed,
// merging it with any overlapping or adjacent stored range.
func RecordLedgerRange(ctx context.Context, start, end int32) error {
	if start <= 0 || end < start {
		return fmt.Errorf("db: invalid ledger range %d-%d", start, end)
	}
	return WithTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT start_ledger, end_ledger FROM indexer_ledger_ranges
			WHERE start_ledger <= $2::bigint + 1 AND end_ledger >= $1::bigint - 1
			FOR UPDATE`, start, end)
		if err != nil {
			return fmt.Errorf("db: select overlapping ledger ranges: %w", err)
		}
		overlapping := []LedgerRange{{StartLedger: start, EndLedger: end}}
		for rows.Next() {
			var r LedgerRange
			if err := rows.Scan(&r.StartLedger, &r.EndLedger); err != nil {
				rows.Close()
				return fmt.Errorf("db: scan ledger range: %w", err)
			}
			overlapping = append(overlapping, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("db: iterate ledger ranges: %w", err)
		}

		merged := MergeLedgerRanges(overlapping)[0]
		if _, err := tx.Exec(ctx, `
			DELETE FROM indexer_ledger_ranges
			WHERE start_ledger <= $2::bigint + 1 AND end_ledger >= $1::bigint - 1`, start, end); err != nil {
			return fmt.Errorf("db: delete merged ledger ranges: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO indexer_ledger_ranges (start_ledger, end_ledger) VALUES ($1, $2)`,
			merged.StartLedger, merged.EndLedger); err != nil {
			return fmt.Errorf("db: insert ledger range: %w", err)
		}
		return nil
	})
}

// GetLedgerGaps lists the gaps between recorded processed ranges, oldest first.
func GetLedgerGaps(ctx context.Context) ([]LedgerGap, error) {
	if Pool == nil {
		return nil, fmt.Errorf("db: get ledger gaps: database pool not initialized")
	}
	rows, err := Pool.Query(ctx, `SELECT start_ledger, end_ledger FROM indexer_ledger_ranges ORDER BY start_ledger`)
	if err != nil {
		return nil, fmt.Errorf("db: get ledger ranges: %w", err)
	}
	defer rows.Close()
	var ranges []LedgerRange
	for rows.Next() {
		var r LedgerRange
		if err := rows.Scan(&r.StartLedger, &r.EndLedger); err != nil {
			return nil, fmt.Errorf("db: scan ledger range: %w", err)
		}
		ranges = append(ranges, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: iterate ledger ranges: %w", err)
	}
	return FindLedgerGaps(ranges), nil
}
