package retention

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"trusttrove/indexer/db"
)

// RetentionDeleted counts webhook delivery rows removed by the retention job,
// by terminal status.
var RetentionDeleted = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "webhook_delivery_retention_deleted_total",
	Help: "Terminal webhook delivery attempt rows deleted by the retention job.",
}, []string{"status"})

func init() {
	prometheus.MustRegister(RetentionDeleted)
}

// RetentionRun is the outcome of one retention run.
type RetentionRun struct {
	At      time.Time `json:"at"`
	Deleted db.WebhookRetentionResult
	Err     error
}

var (
	lastRunMu sync.RWMutex
	lastRun   *RetentionRun
)

// LastRetentionRun returns the most recent run, or nil if none has happened.
func LastRetentionRun() *RetentionRun {
	lastRunMu.RLock()
	defer lastRunMu.RUnlock()
	if lastRun == nil {
		return nil
	}
	cp := *lastRun
	return &cp
}

// RetentionJob periodically deletes terminal (delivered / dead-lettered)
// webhook delivery rows older than Days. Pending deliveries and subscriptions
// are always preserved.
type RetentionJob struct {
	Days     int
	Interval time.Duration

	prune func(context.Context, int) (db.WebhookRetentionResult, error)
	now   func() time.Time
}

// NewRetentionJob builds a job; Days <= 0 disables it.
func NewRetentionJob(days int, interval time.Duration) *RetentionJob {
	if interval <= 0 {
		interval = 24 * time.Hour
	}
	return &RetentionJob{Days: days, Interval: interval, prune: db.PruneTerminalWebhookDeliveries, now: time.Now}
}

// RunOnce performs a single retention pass, records its outcome, and reports
// the deletion counts via logs and metrics.
func (j *RetentionJob) RunOnce(ctx context.Context) RetentionRun {
	run := RetentionRun{At: j.now()}
	if j.Days <= 0 {
		return run
	}
	run.Deleted, run.Err = j.prune(ctx, j.Days)
	if run.Err != nil {
		slog.Error("webhook delivery retention failed", "error", run.Err)
	} else {
		RetentionDeleted.WithLabelValues("delivered").Add(float64(run.Deleted.Delivered))
		RetentionDeleted.WithLabelValues("dead_letter").Add(float64(run.Deleted.DeadLetter))
		slog.Info("webhook delivery retention completed",
			"retention_days", j.Days,
			"deleted_delivered", run.Deleted.Delivered,
			"deleted_dead_letter", run.Deleted.DeadLetter)
	}
	lastRunMu.Lock()
	lastRun = &run
	lastRunMu.Unlock()
	return run
}

// Start runs the job until ctx is cancelled. It returns immediately when
// retention is disabled (Days <= 0).
func (j *RetentionJob) Start(ctx context.Context) {
	if j.Days <= 0 {
		slog.Info("webhook delivery retention disabled; set WEBHOOK_RETENTION_DAYS to enable")
		return
	}
	j.RunOnce(ctx)
	t := time.NewTicker(j.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			j.RunOnce(ctx)
		}
	}
}
