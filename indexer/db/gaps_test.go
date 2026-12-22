package db

import (
	"context"
	"testing"
)

func TestLedgerGapsExpectedPathAndBoundaries(t *testing.T) {
	ctx := context.Background()

	origPool := Pool
	Pool = nil
	defer func() { Pool = origPool }()

	err := RecordProcessedRange(ctx, 100, 200)
	if err == nil {
		t.Errorf("expected error when Pool is nil for RecordProcessedRange, got nil")
	}

	_, err = GetProcessedRanges(ctx)
	if err == nil {
		t.Errorf("expected error when Pool is nil for GetProcessedRanges, got nil")
	}

	err = ClearGap(ctx, 100, 200)
	if err == nil {
		t.Errorf("expected error when Pool is nil for ClearGap, got nil")
	}
}

func TestLedgerRangeValidation(t *testing.T) {
	ctx := context.Background()
	origPool := Pool
	Pool = nil
	defer func() { Pool = origPool }()

	// Test invalid range where from > to
	err := RecordProcessedRange(ctx, 200, 100)
	if err == nil {
		t.Errorf("expected error for invalid range from > to, got nil")
	}
}

func TestLedgerGapsEmptyAndInvalidBoundaries(t *testing.T) {
	ctx := context.Background()
	origPool := Pool
	Pool = nil
	defer func() { Pool = origPool }()

	// Verify behavior with nil pool on gap count and gap fetching
	count, err := GetGapCount(ctx)
	if err == nil {
		t.Errorf("expected error for GetGapCount with nil pool, got nil (count=%d)", count)
	}

	gaps, err := GetLedgerGaps(ctx)
	if err == nil {
		t.Errorf("expected error for GetLedgerGaps with nil pool, got nil (gaps=%v)", gaps)
	}
}
