package db

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func getEnvOrSkip(t *testing.T) string {
	t.Helper()
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	t.Skip("TEST_DATABASE_URL not set")
	return ""
}

func TestInitLedgerRangesTable_CreatesTables(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	// Verify tables exist by inserting a range.
	_, err = pool.Exec(ctx, `
		INSERT INTO ledger_ranges (start_seq, end_seq, created_at)
		VALUES (1, 100, NOW())
	`)
	if err != nil {
		t.Fatalf("insert into ledger_ranges: %v", err)
	}
}

func TestRecordLedgerRange_InsertsAndExtends(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	// Record first range.
	err = RecordLedgerRange(ctx, pool, 1, 100)
	if err != nil {
		t.Fatalf("record first range: %v", err)
	}

	// Record overlapping range that extends the existing one.
	err = RecordLedgerRange(ctx, pool, 50, 200)
	if err != nil {
		t.Fatalf("record extended range: %v", err)
	}

	// Should have one range covering 1-200.
	var startSeq, endSeq int32
	err = pool.QueryRow(ctx, `SELECT start_seq, end_seq FROM ledger_ranges`).Scan(&startSeq, &endSeq)
	if err != nil {
		t.Fatalf("query ranges: %v", err)
	}
	if startSeq != 1 || endSeq != 200 {
		t.Errorf("expected range 1-200, got %d-%d", startSeq, endSeq)
	}
}

func TestRecordLedgerRange_InvalidRange(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	err = RecordLedgerRange(ctx, pool, 200, 100)
	if err == nil {
		t.Error("expected error for start > end")
	}
}

func TestGetGaps_Empty(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	// Clear any existing data.
	pool.Exec(ctx, `TRUNCATE ledger_ranges, ledger_gaps`)

	gaps, err := GetGaps(ctx, pool)
	if err != nil {
		t.Fatalf("get gaps: %v", err)
	}
	if len(gaps) != 0 {
		t.Errorf("expected no gaps, got %d", len(gaps))
	}
}

func TestGetGaps_ReturnsUnclearedGaps(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	pool.Exec(ctx, `TRUNCATE ledger_ranges, ledger_gaps`)

	// Insert gap directly.
	now := time.Now()
	_, err = pool.Exec(ctx, `
		INSERT INTO ledger_gaps (start_seq, end_seq, discovered_at)
		VALUES ($1, $2, $3)
	`, 201, 300, now)
	if err != nil {
		t.Fatalf("insert gap: %v", err)
	}

	gaps, err := GetGaps(ctx, pool)
	if err != nil {
		t.Fatalf("get gaps: %v", err)
	}
	if len(gaps) != 1 {
		t.Fatalf("expected 1 gap, got %d", len(gaps))
	}
	if gaps[0].StartSeq != 201 || gaps[0].EndSeq != 300 {
		t.Errorf("expected gap 201-300, got %d-%d", gaps[0].StartSeq, gaps[0].EndSeq)
	}
}

func TestCountGaps_ReturnsCorrectCount(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	pool.Exec(ctx, `TRUNCATE ledger_ranges, ledger_gaps`)

	count, err := CountGaps(ctx, pool)
	if err != nil {
		t.Fatalf("count gaps: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 gaps, got %d", count)
	}

	pool.Exec(ctx, `INSERT INTO ledger_gaps (start_seq, end_seq) VALUES (1, 10)`)
	pool.Exec(ctx, `INSERT INTO ledger_gaps (start_seq, end_seq) VALUES (20, 30)`)

	count, err = CountGaps(ctx, pool)
	if err != nil {
		t.Fatalf("count gaps: %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 gaps, got %d", count)
	}
}

func TestMarkGapsCleared_ClearsOverlappingGaps(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	pool.Exec(ctx, `TRUNCATE ledger_ranges, ledger_gaps`)

	// Insert two gaps.
	pool.Exec(ctx, `INSERT INTO ledger_gaps (start_seq, end_seq) VALUES ($1, $2)`, 1, 10)
	pool.Exec(ctx, `INSERT INTO ledger_gaps (start_seq, end_seq) VALUES ($1, $2)`, 20, 30)

	// Clear gaps that overlap with 5-25.
	err = MarkGapsCleared(ctx, pool, 5, 25)
	if err != nil {
		t.Fatalf("mark gaps cleared: %v", err)
	}

	count, err := CountGaps(ctx, pool)
	if err != nil {
		t.Fatalf("count gaps: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 remaining gap, got %d", count)
	}
}

func TestDiscoverGaps_DetectsGapsBetweenRanges(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	pool.Exec(ctx, `TRUNCATE ledger_ranges, ledger_gaps`)

	// Record two ranges with a gap between them.
	pool.Exec(ctx, `INSERT INTO ledger_ranges (start_seq, end_seq) VALUES ($1, $2)`, 1, 100)
	pool.Exec(ctx, `INSERT INTO ledger_ranges (start_seq, end_seq) VALUES ($1, $2)`, 150, 200)

	count, err := DiscoverGaps(ctx, pool)
	if err != nil {
		t.Fatalf("discover gaps: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 gap discovered, got %d", count)
	}

	gaps, err := GetGaps(ctx, pool)
	if err != nil {
		t.Fatalf("get gaps: %v", err)
	}
	if len(gaps) != 1 || gaps[0].StartSeq != 101 || gaps[0].EndSeq != 149 {
		t.Errorf("expected gap 101-149, got %+v", gaps)
	}
}

func TestDiscoverGaps_DoesNotDuplicateExistingGaps(t *testing.T) {
	url := getEnvOrSkip(t)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	ctx := context.Background()
	if err := InitLedgerRangesTable(ctx, pool); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	pool.Exec(ctx, `TRUNCATE ledger_ranges, ledger_gaps`)
	pool.Exec(ctx, `INSERT INTO ledger_ranges (start_seq, end_seq) VALUES ($1, $2)`, 1, 100)
	pool.Exec(ctx, `INSERT INTO ledger_ranges (start_seq, end_seq) VALUES ($1, $2)`, 150, 200)

	// Discover first time.
	count1, err := DiscoverGaps(ctx, pool)
	if err != nil {
		t.Fatalf("first discover: %v", err)
	}

	// Discover second time should not create duplicates.
	count2, err := DiscoverGaps(ctx, pool)
	if err != nil {
		t.Fatalf("second discover: %v", err)
	}
	if count1 != count2 {
		t.Errorf("expected no new gaps on second discover, got %d vs %d", count2, count1)
	}
}
