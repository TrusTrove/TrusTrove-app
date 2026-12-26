package api

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	// InvoicesIndexed counts the total number of invoice events processed by the indexer.
	InvoicesIndexed = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "trustrove",
		Name:      "invoices_indexed_total",
		Help:      "Total number of invoice events indexed, partitioned by event type.",
	}, []string{"event_type"})

	// WebhookDeliveriesTotal tracks webhook delivery outcomes.
	WebhookDeliveriesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "trustrove",
		Name:      "webhook_deliveries_total",
		Help:      "Total number of webhook delivery attempts, partitioned by outcome.",
	}, []string{"outcome"}) // delivered | retried | dead_lettered

	// webhookLatencyBuckets spans a healthy sub-second delivery up to a queue
	// that is hours behind, so a stalled queue is distinguishable from a slow one.
	webhookLatencyBuckets = []float64{0.05, 0.25, 1, 5, 15, 60, 300, 900, 3600, 14400, 86400}

	// WebhookQueueAgeSeconds is how long a delivery had been due (its
	// next_attempt_at) when an attempt finished, partitioned by the outcome of
	// that attempt. A growing value means the worker is not keeping up. The
	// only label is the outcome: subscription URLs and secrets are never used.
	WebhookQueueAgeSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "trustrove",
		Name:      "webhook_queue_age_seconds",
		Help:      "Seconds a webhook delivery had been due when an attempt finished, partitioned by outcome.",
		Buckets:   webhookLatencyBuckets,
	}, []string{"outcome"}) // delivered | retried | dead_lettered

	// WebhookDeliveryLatencySeconds is the end-to-end time from a delivery row
	// being enqueued (created_at) to an attempt finishing, partitioned by the
	// outcome of that attempt.
	WebhookDeliveryLatencySeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "trustrove",
		Name:      "webhook_delivery_latency_seconds",
		Help:      "Seconds from webhook delivery enqueue to the end of an attempt, partitioned by outcome.",
		Buckets:   webhookLatencyBuckets,
	}, []string{"outcome"}) // delivered | retried | dead_lettered

	// ListenerLastLedger is the most recently processed ledger sequence number.
	ListenerLastLedger = promauto.NewGauge(prometheus.GaugeOpts{
		Namespace: "trustrove",
		Name:      "listener_last_ledger",
		Help:      "Most recently processed Soroban ledger sequence number.",
	})

	// DBQueryDuration observes latencies for database queries.
	DBQueryDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "trustrove",
		Name:      "db_query_duration_seconds",
		Help:      "Duration of database queries in seconds.",
		Buckets:   prometheus.DefBuckets,
	}, []string{"query"})
)

// ObserveWebhookDeliveryTiming records queue age and end-to-end latency for a
// finished delivery attempt. dueAt is when the delivery became eligible
// (next_attempt_at), enqueuedAt is when it was created and now is when the
// attempt finished. Negative durations (clock skew) are clamped to zero.
func ObserveWebhookDeliveryTiming(outcome string, enqueuedAt, dueAt, now time.Time) {
	WebhookQueueAgeSeconds.WithLabelValues(outcome).Observe(nonNegativeSeconds(now.Sub(dueAt)))
	WebhookDeliveryLatencySeconds.WithLabelValues(outcome).Observe(nonNegativeSeconds(now.Sub(enqueuedAt)))
}

func nonNegativeSeconds(d time.Duration) float64 {
	if d < 0 {
		return 0
	}
	return d.Seconds()
}

// MetricsHandler returns the Prometheus HTTP handler for the /metrics endpoint.
func MetricsHandler() http.Handler {
	return promhttp.Handler()
}
