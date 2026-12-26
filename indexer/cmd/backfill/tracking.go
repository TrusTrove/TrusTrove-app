package main

import (
	"context"
	"log/slog"
	"time"

	"trusttrove/indexer/db"
)

// jobStore is the durable state a tracked backfill writes to.
type jobStore interface {
	Progress(ctx context.Context, id int64, ledger int32) error
	Complete(ctx context.Context, id int64) error
	Fail(ctx context.Context, id int64, message string) error
}

// dbJobStore persists job state in the backfill_jobs table.
type dbJobStore struct{}

func (dbJobStore) Progress(ctx context.Context, id int64, ledger int32) error {
	return db.UpdateBackfillJobProgress(ctx, db.Pool, id, ledger)
}

func (dbJobStore) Complete(ctx context.Context, id int64) error {
	return db.CompleteBackfillJob(ctx, db.Pool, id)
}

func (dbJobStore) Fail(ctx context.Context, id int64, message string) error {
	return db.FailBackfillJob(ctx, db.Pool, id, message)
}

// runTrackedBackfill runs the backfill and records its outcome on the job:
// progress as ledgers are applied, then completed or failed with the error.
// Final writes use a fresh context so a cancelled run can still record that it
// failed. A failure to record state is logged but never hides the run's result.
func runTrackedBackfill(ctx context.Context, store jobStore, jobID int64, setProgress func(func(int32)), run func() error) error {
	setProgress(func(ledger int32) {
		if err := store.Progress(ctx, jobID, ledger); err != nil {
			slog.Warn("backfill: could not record progress", "jobId", jobID, "ledger", ledger, "error", err)
		}
	})

	runErr := run()

	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if runErr != nil {
		if err := store.Fail(finalCtx, jobID, runErr.Error()); err != nil {
			slog.Warn("backfill: could not record failure", "jobId", jobID, "error", err)
		}
		return runErr
	}
	if err := store.Complete(finalCtx, jobID); err != nil {
		slog.Warn("backfill: could not record completion", "jobId", jobID, "error", err)
	}
	return nil
}
