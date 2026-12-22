package listener

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"trusttrove/indexer/config"
)

type recordedRange struct{ start, end int32 }

func backfillTestListener(t *testing.T, rpcStatus int) (*EventListener, *[]recordedRange) {
	t.Helper()
	server := stubSorobanRPC(t, func(string) (any, int) {
		if rpcStatus != http.StatusOK {
			return nil, rpcStatus
		}
		return map[string]any{"events": []any{}, "latestLedger": uint32(200)}, http.StatusOK
	})
	l := newTestEventListener(t, func(c *config.Config) {
		c.SorobanRPCURL = server.URL
		c.RegistryContractID = "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C"
	})
	var got []recordedRange
	l.recordLedgerRangeFn = func(_ context.Context, start, end int32) error {
		got = append(got, recordedRange{start, end})
		return nil
	}
	return l, &got
}

func TestBackfillRangeRecordsRangeOnSuccess(t *testing.T) {
	l, got := backfillTestListener(t, http.StatusOK)

	if err := l.BackfillRange(context.Background(), 124, 130); err != nil {
		t.Fatalf("BackfillRange: %v", err)
	}
	if len(*got) != 1 || (*got)[0] != (recordedRange{124, 130}) {
		t.Fatalf("recorded ranges = %v, want [{124 130}]", *got)
	}
}

func TestBackfillRangeDoesNotRecordOnFailure(t *testing.T) {
	l, got := backfillTestListener(t, http.StatusInternalServerError)

	if err := l.BackfillRange(context.Background(), 124, 130); err == nil {
		t.Fatal("expected backfill to fail when the RPC fails")
	}
	if len(*got) != 0 {
		t.Fatalf("a failed backfill must not clear gaps, recorded %v", *got)
	}
}

func TestRecordProcessedRangeSkipsEmptyAndSurvivesStoreErrors(t *testing.T) {
	l, got := backfillTestListener(t, http.StatusOK)

	l.recordProcessedRange(context.Background(), 10, 9) // nothing was processed
	l.recordProcessedRange(context.Background(), 0, 5)  // invalid start
	if len(*got) != 0 {
		t.Fatalf("empty ranges must not be recorded, got %v", *got)
	}

	l.recordLedgerRangeFn = func(context.Context, int32, int32) error { return errors.New("db down") }
	l.recordProcessedRange(context.Background(), 10, 20) // must not panic or return an error
}
