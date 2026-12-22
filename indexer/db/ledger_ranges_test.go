package db

import (
	"context"
	"reflect"
	"testing"
)

func TestMergeLedgerRanges(t *testing.T) {
	tests := []struct {
		name string
		in   []LedgerRange
		want []LedgerRange
	}{
		{"empty", nil, []LedgerRange{}},
		{"single", []LedgerRange{{1, 5}}, []LedgerRange{{1, 5}}},
		{"adjacent ranges combine", []LedgerRange{{1, 5}, {6, 9}}, []LedgerRange{{1, 9}}},
		{"overlapping ranges combine", []LedgerRange{{1, 8}, {5, 12}}, []LedgerRange{{1, 12}}},
		{"contained range absorbed", []LedgerRange{{1, 20}, {5, 8}}, []LedgerRange{{1, 20}}},
		{"unsorted input", []LedgerRange{{20, 30}, {1, 5}}, []LedgerRange{{1, 5}, {20, 30}}},
		{"no int32 overflow at the top", []LedgerRange{{1, 2147483647}, {2147483647, 2147483647}}, []LedgerRange{{1, 2147483647}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MergeLedgerRanges(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMergeLedgerRangesDoesNotMutateInput(t *testing.T) {
	in := []LedgerRange{{20, 30}, {1, 5}}
	MergeLedgerRanges(in)
	if in[0].StartLedger != 20 {
		t.Fatalf("input was reordered: %v", in)
	}
}

func TestFindLedgerGaps(t *testing.T) {
	tests := []struct {
		name string
		in   []LedgerRange
		want []LedgerGap
	}{
		{"no ranges", nil, []LedgerGap{}},
		{"one range has no gap", []LedgerRange{{10, 20}}, []LedgerGap{}},
		{"contiguous ranges have no gap", []LedgerRange{{10, 20}, {21, 30}}, []LedgerGap{}},
		{"skipped ledgers are a gap", []LedgerRange{{10, 20}, {25, 30}}, []LedgerGap{{21, 24}}},
		{"single skipped ledger", []LedgerRange{{10, 20}, {22, 30}}, []LedgerGap{{21, 21}}},
		{"several gaps in order", []LedgerRange{{50, 60}, {1, 10}, {20, 30}}, []LedgerGap{{11, 19}, {31, 49}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FindLedgerGaps(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// A gap is cleared only once a range covering it is recorded (a successful
// backfill); a partial backfill shrinks it instead.
func TestGapClearsOnlyWhenBackfillCoversIt(t *testing.T) {
	ranges := []LedgerRange{{1, 10}, {20, 30}}

	partial := append(append([]LedgerRange{}, ranges...), LedgerRange{11, 14})
	if got, want := FindLedgerGaps(partial), []LedgerGap{{15, 19}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("partial backfill: got %v, want %v", got, want)
	}

	full := append(append([]LedgerRange{}, ranges...), LedgerRange{11, 19})
	if got := FindLedgerGaps(full); len(got) != 0 {
		t.Fatalf("full backfill must clear the gap, got %v", got)
	}
}

func TestRecordLedgerRangeRejectsInvalidRange(t *testing.T) {
	for _, r := range []LedgerRange{{0, 5}, {-1, 5}, {9, 3}} {
		if err := RecordLedgerRange(context.Background(), r.StartLedger, r.EndLedger); err == nil {
			t.Errorf("RecordLedgerRange(%d,%d) should fail", r.StartLedger, r.EndLedger)
		}
	}
}

// --- Integration test (requires TEST_DATABASE_URL) ---

func TestRecordLedgerRangeMergesAndClearsGaps_Integration(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()

	reset := func() {
		if _, err := Pool.Exec(ctx, `DELETE FROM indexer_ledger_ranges`); err != nil {
			t.Fatalf("reset indexer_ledger_ranges: %v", err)
		}
	}
	reset()
	t.Cleanup(reset)

	record := func(start, end int32) {
		t.Helper()
		if err := RecordLedgerRange(ctx, start, end); err != nil {
			t.Fatalf("RecordLedgerRange(%d,%d): %v", start, end, err)
		}
	}
	gaps := func() []LedgerGap {
		t.Helper()
		got, err := GetLedgerGaps(ctx)
		if err != nil {
			t.Fatalf("GetLedgerGaps: %v", err)
		}
		return got
	}

	if got := gaps(); len(got) != 0 {
		t.Fatalf("empty table must have no gaps, got %v", got)
	}

	record(1, 10)
	record(20, 30)
	if got, want := gaps(), []LedgerGap{{11, 19}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after two ranges: got %v, want %v", got, want)
	}

	// A partial backfill shrinks the gap but does not clear it.
	record(11, 14)
	if got, want := gaps(), []LedgerGap{{15, 19}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after partial backfill: got %v, want %v", got, want)
	}

	// Re-recording an overlapping range is idempotent.
	record(5, 12)
	if got, want := gaps(), []LedgerGap{{15, 19}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after overlapping record: got %v, want %v", got, want)
	}

	// Covering the rest clears the gap and leaves one merged row.
	record(15, 19)
	if got := gaps(); len(got) != 0 {
		t.Fatalf("after full backfill the gap must be cleared, got %v", got)
	}
	var rows int
	if err := Pool.QueryRow(ctx, `SELECT COUNT(*) FROM indexer_ledger_ranges`).Scan(&rows); err != nil {
		t.Fatalf("count ranges: %v", err)
	}
	if rows != 1 {
		t.Fatalf("expected ranges to merge into one row, got %d", rows)
	}
}
