package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
)

// getBackfillJobFn reads a backfill job from durable state. It is a variable
// so handler tests can run without a database.
var getBackfillJobFn = func(ctx context.Context, id int64) (*db.BackfillJob, error) {
	return db.GetBackfillJob(ctx, db.Pool, id)
}

// backfillJobResponse is the public view of a backfill job.
type backfillJobResponse struct {
	ID            int64      `json:"id"`
	FromLedger    int32      `json:"from_ledger"`
	ToLedger      int32      `json:"to_ledger"`
	CurrentLedger int32      `json:"current_ledger"`
	Progress      float64    `json:"progress"`
	Status        string     `json:"status"`
	Completed     bool       `json:"completed"`
	LastError     *string    `json:"last_error"`
	StartedAt     time.Time  `json:"started_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	CompletedAt   *time.Time `json:"completed_at"`
}

// HandleGetBackfillJob reports the durable state of one bounded backfill job:
// its ledger range, current ledger, progress, last error and completion. It is
// strictly read-only; it never launches, resumes or retries a job.
func (h *APIHandler) HandleGetBackfillJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserAddress(r.Context()); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid backfill job id", http.StatusBadRequest)
		return
	}

	job, err := getBackfillJobFn(r.Context(), id)
	if errors.Is(err, db.ErrBackfillJobNotFound) {
		http.Error(w, "backfill job not found", http.StatusNotFound)
		return
	}
	if err != nil {
		internalError(w, r, "failed to retrieve backfill job", err)
		return
	}

	writeJSON(w, http.StatusOK, backfillJobResponse{
		ID:            job.ID,
		FromLedger:    job.FromLedger,
		ToLedger:      job.ToLedger,
		CurrentLedger: job.CurrentLedger,
		Progress:      job.Progress(),
		Status:        job.Status,
		Completed:     job.Status == db.BackfillCompleted,
		LastError:     job.LastError,
		StartedAt:     job.StartedAt,
		UpdatedAt:     job.UpdatedAt,
		CompletedAt:   job.CompletedAt,
	})
}
