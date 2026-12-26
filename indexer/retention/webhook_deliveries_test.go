package retention

import (
	"context"
	"errors"
	"testing"
	"time"

	"trusttrove/indexer/db"
)

func TestRetentionJob_ReportsDeletionCounts(t *testing.T) {
	var gotDays int
	j := NewRetentionJob(30, time.Hour)
	j.prune = func(_ context.Context, days int) (db.WebhookRetentionResult, error) {
		gotDays = days
		return db.WebhookRetentionResult{Delivered: 5, DeadLetter: 2}, nil
	}
	run := j.RunOnce(context.Background())
	if gotDays != 30 || run.Err != nil || run.Deleted.Total() != 7 {
		t.Fatalf("days=%d run=%+v", gotDays, run)
	}
	if last := LastRetentionRun(); last == nil || last.Deleted.Delivered != 5 || last.Deleted.DeadLetter != 2 {
		t.Fatalf("last run not recorded: %+v", last)
	}
}

func TestRetentionJob_DisabledNeverPrunes(t *testing.T) {
	j := NewRetentionJob(0, time.Hour)
	j.prune = func(context.Context, int) (db.WebhookRetentionResult, error) {
		t.Fatal("prune must not run when retention is disabled")
		return db.WebhookRetentionResult{}, nil
	}
	if run := j.RunOnce(context.Background()); run.Deleted.Total() != 0 || run.Err != nil {
		t.Fatalf("unexpected run: %+v", run)
	}
	done := make(chan struct{})
	go func() { j.Start(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Start should return immediately when disabled")
	}
}

func TestRetentionJob_RecordsFailure(t *testing.T) {
	j := NewRetentionJob(7, time.Hour)
	j.prune = func(context.Context, int) (db.WebhookRetentionResult, error) {
		return db.WebhookRetentionResult{}, errors.New("boom")
	}
	if run := j.RunOnce(context.Background()); run.Err == nil {
		t.Fatal("expected error to be recorded")
	}
}

func TestPruneTerminalWebhookDeliveries_RejectsNonPositiveDays(t *testing.T) {
	for _, d := range []int{0, -5} {
		if _, err := db.PruneTerminalWebhookDeliveries(context.Background(), d); err == nil {
			t.Errorf("days=%d accepted", d)
		}
	}
}
