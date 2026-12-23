package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Backfill job statuses.
const (
	BackfillRunning   = "running"
	BackfillCompleted = "completed"
	BackfillFailed    = "failed"
)

// maxBackfillErrorLen bounds the stored error text so a verbose RPC failure
// cannot bloat the row or the status response.
const maxBackfillErrorLen = 500

// ErrBackfillJobNotFound is returned when no backfill job has the given id.
var ErrBackfillJobNotFound = errors.New("backfill job not found")

// BackfillJob is the durable record of one bounded backfill run.
type BackfillJob struct {
	ID            int64      `json:"id"`
	FromLedger    int32      `json:"from_ledger"`
	ToLedger      int32      `json:"to_ledger"`
	CurrentLedger int32      `json:"current_ledger"`
	Status        string     `json:"status"`
	LastError     *string    `json:"last_error"`
	StartedAt     time.Time  `json:"started_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	CompletedAt   *time.Time `json:"completed_at"`
}

// Progress returns the fraction of the range already processed, from 0 to 1.
// A completed job always reports 1.
func (j *BackfillJob) Progress() float64 {
	if j.Status == BackfillCompleted {
		return 1
	}
	total := int64(j.ToLedger) - int64(j.FromLedger) + 1
	if total <= 0 {
		return 0
	}
	done := int64(j.CurrentLedger) - int64(j.FromLedger) + 1
	if done < 0 {
		done = 0
	}
	if done > total {
		done = total
	}
	return float64(done) / float64(total)
}

// TruncateBackfillError shortens an error message to the stored limit.
func TruncateBackfillError(msg string) string {
	if len(msg) <= maxBackfillErrorLen {
		return msg
	}
	return msg[:maxBackfillErrorLen]
}

const backfillJobColumns = `id, from_ledger, to_ledger, current_ledger, status, last_error, started_at, updated_at, completed_at`

// CreateBackfillJob records a new running job for the inclusive range.
func CreateBackfillJob(ctx context.Context, q Querier, fromLedger, toLedger int32) (*BackfillJob, error) {
	if fromLedger <= 0 || toLedger < fromLedger {
		return nil, fmt.Errorf("db: create backfill job: invalid range from=%d to=%d", fromLedger, toLedger)
	}
	row := q.QueryRow(ctx, `
		INSERT INTO backfill_jobs (from_ledger, to_ledger, current_ledger)
		VALUES ($1, $2, $3)
		RETURNING `+backfillJobColumns, fromLedger, toLedger, fromLedger-1)
	job, err := scanBackfillJob(row)
	if err != nil {
		return nil, fmt.Errorf("db: create backfill job: %w", err)
	}
	return job, nil
}

// UpdateBackfillJobProgress advances current_ledger. It never moves backwards
// and never past the end of the range, and only touches running jobs.
func UpdateBackfillJobProgress(ctx context.Context, q Querier, id int64, currentLedger int32) error {
	_, err := q.Exec(ctx, `
		UPDATE backfill_jobs
		SET current_ledger = LEAST(GREATEST(current_ledger, $2), to_ledger), updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND status = 'running'`, id, currentLedger)
	if err != nil {
		return fmt.Errorf("db: update backfill job progress: %w", err)
	}
	return nil
}

// CompleteBackfillJob marks a job finished and moves it to the end of its range.
func CompleteBackfillJob(ctx context.Context, q Querier, id int64) error {
	_, err := q.Exec(ctx, `
		UPDATE backfill_jobs
		SET status = 'completed', current_ledger = to_ledger, last_error = NULL,
		    updated_at = CURRENT_TIMESTAMP, completed_at = CURRENT_TIMESTAMP
		WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("db: complete backfill job: %w", err)
	}
	return nil
}

// FailBackfillJob marks a job failed and keeps the (truncated) error message.
func FailBackfillJob(ctx context.Context, q Querier, id int64, message string) error {
	_, err := q.Exec(ctx, `
		UPDATE backfill_jobs
		SET status = 'failed', last_error = $2, updated_at = CURRENT_TIMESTAMP, completed_at = CURRENT_TIMESTAMP
		WHERE id = $1`, id, TruncateBackfillError(message))
	if err != nil {
		return fmt.Errorf("db: fail backfill job: %w", err)
	}
	return nil
}

// GetBackfillJob reads a job's durable state. It only reads: it never starts
// or resumes a job. It returns ErrBackfillJobNotFound for an unknown id.
func GetBackfillJob(ctx context.Context, q Querier, id int64) (*BackfillJob, error) {
	row := q.QueryRow(ctx, `SELECT `+backfillJobColumns+` FROM backfill_jobs WHERE id = $1`, id)
	job, err := scanBackfillJob(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrBackfillJobNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("db: get backfill job: %w", err)
	}
	return job, nil
}

func scanBackfillJob(row pgx.Row) (*BackfillJob, error) {
	var j BackfillJob
	if err := row.Scan(&j.ID, &j.FromLedger, &j.ToLedger, &j.CurrentLedger, &j.Status,
		&j.LastError, &j.StartedAt, &j.UpdatedAt, &j.CompletedAt); err != nil {
		return nil, err
	}
	return &j, nil
}
