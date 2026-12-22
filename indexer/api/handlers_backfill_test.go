package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
)

func backfillRequest(t *testing.T, id string, authed bool) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/backfill/jobs/"+id, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	if authed {
		ctx = WithUserAddress(ctx, "GTESTUSER")
	}
	return req.WithContext(ctx)
}

func stubBackfillJob(t *testing.T, fn func(context.Context, int64) (*db.BackfillJob, error)) {
	t.Helper()
	orig := getBackfillJobFn
	getBackfillJobFn = fn
	t.Cleanup(func() { getBackfillJobFn = orig })
}

func TestHandleGetBackfillJob(t *testing.T) {
	h := newTestHandler(t)
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	lastErr := "rpc timeout"
	stubBackfillJob(t, func(_ context.Context, id int64) (*db.BackfillJob, error) {
		if id != 42 {
			return nil, db.ErrBackfillJobNotFound
		}
		return &db.BackfillJob{
			ID: 42, FromLedger: 101, ToLedger: 200, CurrentLedger: 150,
			Status: db.BackfillFailed, LastError: &lastErr, StartedAt: started, UpdatedAt: started,
		}, nil
	})

	w := httptest.NewRecorder()
	h.HandleGetBackfillJob(w, backfillRequest(t, "42", true))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var got backfillJobResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ID != 42 || got.FromLedger != 101 || got.ToLedger != 200 || got.CurrentLedger != 150 {
		t.Errorf("range/current = %+v", got)
	}
	if got.Progress != 0.5 || got.Completed || got.Status != "failed" {
		t.Errorf("progress=%v completed=%v status=%s; want 0.5 false failed", got.Progress, got.Completed, got.Status)
	}
	if got.LastError == nil || *got.LastError != "rpc timeout" {
		t.Errorf("last_error = %v", got.LastError)
	}
}

func TestHandleGetBackfillJobCompleted(t *testing.T) {
	h := newTestHandler(t)
	now := time.Now()
	stubBackfillJob(t, func(context.Context, int64) (*db.BackfillJob, error) {
		return &db.BackfillJob{ID: 1, FromLedger: 1, ToLedger: 10, CurrentLedger: 10,
			Status: db.BackfillCompleted, StartedAt: now, UpdatedAt: now, CompletedAt: &now}, nil
	})
	w := httptest.NewRecorder()
	h.HandleGetBackfillJob(w, backfillRequest(t, "1", true))
	var got backfillJobResponse
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if !got.Completed || got.Progress != 1 || got.CompletedAt == nil || got.LastError != nil {
		t.Errorf("completed job response = %+v", got)
	}
}

func TestHandleGetBackfillJobBoundaries(t *testing.T) {
	h := newTestHandler(t)
	calls := 0
	stubBackfillJob(t, func(context.Context, int64) (*db.BackfillJob, error) {
		calls++
		return nil, db.ErrBackfillJobNotFound
	})

	tests := []struct {
		name   string
		id     string
		authed bool
		want   int
	}{
		{"unauthenticated", "1", false, http.StatusUnauthorized},
		{"non numeric id", "abc", true, http.StatusBadRequest},
		{"zero id", "0", true, http.StatusBadRequest},
		{"negative id", "-3", true, http.StatusBadRequest},
		{"unknown job", "99", true, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.HandleGetBackfillJob(w, backfillRequest(t, tt.id, tt.authed))
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
	if calls != 1 {
		t.Errorf("store reads = %d, want 1 (only the unknown-job case reaches the store)", calls)
	}
}

func TestHandleGetBackfillJobStoreErrorIsGeneric(t *testing.T) {
	h := newTestHandler(t)
	stubBackfillJob(t, func(context.Context, int64) (*db.BackfillJob, error) {
		return nil, errors.New("relation backfill_jobs does not exist")
	})
	w := httptest.NewRecorder()
	h.HandleGetBackfillJob(w, backfillRequest(t, "1", true))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if strings.Contains(w.Body.String(), "backfill_jobs") {
		t.Errorf("response leaks internal error: %s", w.Body.String())
	}
}

func TestBackfillJobRouteRequiresAuthAndIsReadOnly(t *testing.T) {
	h := newTestHandler(t)
	stubBackfillJob(t, func(context.Context, int64) (*db.BackfillJob, error) {
		t.Fatal("store must not be read without a valid token")
		return nil, nil
	})
	r, stop := NewRouter(h)
	t.Cleanup(stop)

	req := httptest.NewRequest(http.MethodGet, "/backfill/jobs/1", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("GET without token = %d, want 401", w.Code)
	}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		req := httptest.NewRequest(method, "/backfill/jobs/1", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusMethodNotAllowed && w.Code != http.StatusNotFound {
			t.Errorf("%s /backfill/jobs/1 = %d; the endpoint must not accept writes", method, w.Code)
		}
	}
}
