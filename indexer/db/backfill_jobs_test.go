package db

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestBackfillJobProgress(t *testing.T) {
	tests := []struct {
		name string
		job  BackfillJob
		want float64
	}{
		{"not started", BackfillJob{FromLedger: 101, ToLedger: 200, CurrentLedger: 100, Status: BackfillRunning}, 0},
		{"half way", BackfillJob{FromLedger: 101, ToLedger: 200, CurrentLedger: 150, Status: BackfillRunning}, 0.5},
		{"last ledger processed", BackfillJob{FromLedger: 1, ToLedger: 4, CurrentLedger: 4, Status: BackfillRunning}, 1},
		{"completed", BackfillJob{FromLedger: 1, ToLedger: 4, CurrentLedger: 2, Status: BackfillCompleted}, 1},
		{"failed keeps partial progress", BackfillJob{FromLedger: 1, ToLedger: 4, CurrentLedger: 2, Status: BackfillFailed}, 0.5},
		{"current beyond range is clamped", BackfillJob{FromLedger: 1, ToLedger: 4, CurrentLedger: 9, Status: BackfillRunning}, 1},
		{"current before range is clamped", BackfillJob{FromLedger: 10, ToLedger: 20, CurrentLedger: 0, Status: BackfillRunning}, 0},
		{"degenerate range", BackfillJob{FromLedger: 5, ToLedger: 4, CurrentLedger: 4, Status: BackfillRunning}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.job.Progress(); got != tt.want {
				t.Errorf("Progress() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTruncateBackfillError(t *testing.T) {
	if got := TruncateBackfillError("short"); got != "short" {
		t.Errorf("short message changed: %q", got)
	}
	long := strings.Repeat("x", maxBackfillErrorLen+50)
	if got := TruncateBackfillError(long); len(got) != maxBackfillErrorLen {
		t.Errorf("len = %d, want %d", len(got), maxBackfillErrorLen)
	}
}

func TestCreateBackfillJobRejectsInvalidRange(t *testing.T) {
	// A nil Querier would panic if the insert were attempted.
	for _, r := range [][2]int32{{0, 10}, {-1, 10}, {20, 10}} {
		if _, err := CreateBackfillJob(context.Background(), nil, r[0], r[1]); err == nil {
			t.Errorf("CreateBackfillJob(%d, %d) accepted an invalid range", r[0], r[1])
		}
	}
}

func TestBackfillJobLifecycle(t *testing.T) {
	skipIfNoDB(t)
	ctx := context.Background()

	job, err := CreateBackfillJob(ctx, Pool, 1000, 1099)
	if err != nil {
		t.Fatalf("CreateBackfillJob: %v", err)
	}
	if job.Status != BackfillRunning || job.CurrentLedger != 999 || job.CompletedAt != nil {
		t.Fatalf("new job = %+v", job)
	}

	if err := UpdateBackfillJobProgress(ctx, Pool, job.ID, 1050); err != nil {
		t.Fatalf("progress: %v", err)
	}
	// Progress never moves backwards.
	if err := UpdateBackfillJobProgress(ctx, Pool, job.ID, 1010); err != nil {
		t.Fatalf("progress: %v", err)
	}
	got, err := GetBackfillJob(ctx, Pool, job.ID)
	if err != nil {
		t.Fatalf("GetBackfillJob: %v", err)
	}
	if got.CurrentLedger != 1050 || got.Status != BackfillRunning {
		t.Fatalf("after progress = %+v", got)
	}

	if err := FailBackfillJob(ctx, Pool, job.ID, "rpc unavailable"); err != nil {
		t.Fatalf("fail: %v", err)
	}
	got, _ = GetBackfillJob(ctx, Pool, job.ID)
	if got.Status != BackfillFailed || got.LastError == nil || *got.LastError != "rpc unavailable" || got.CompletedAt == nil {
		t.Fatalf("after fail = %+v", got)
	}

	if err := CompleteBackfillJob(ctx, Pool, job.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	got, _ = GetBackfillJob(ctx, Pool, job.ID)
	if got.Status != BackfillCompleted || got.CurrentLedger != 1099 || got.LastError != nil || got.Progress() != 1 {
		t.Fatalf("after complete = %+v", got)
	}

	if _, err := GetBackfillJob(ctx, Pool, job.ID+1_000_000); !errors.Is(err, ErrBackfillJobNotFound) {
		t.Fatalf("missing job error = %v, want ErrBackfillJobNotFound", err)
	}
}
