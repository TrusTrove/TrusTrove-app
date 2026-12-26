package api

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// histogramSnapshot is the sample count and sum of one outcome series.
type histogramSnapshot struct {
	count uint64
	sum   float64
	found bool
}

func gatherHistogram(t *testing.T, name, outcome string) histogramSnapshot {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}
	for _, mf := range families {
		if mf.GetName() != name {
			continue
		}
		for _, m := range mf.GetMetric() {
			labels := m.GetLabel()
			if len(labels) != 1 || labels[0].GetName() != "outcome" {
				t.Fatalf("%s labels = %v; want only \"outcome\" (no URL or secret labels)", name, labels)
			}
			if labels[0].GetValue() == outcome {
				h := m.GetHistogram()
				return histogramSnapshot{count: h.GetSampleCount(), sum: h.GetSampleSum(), found: true}
			}
		}
	}
	return histogramSnapshot{}
}

func TestObserveWebhookDeliveryTiming(t *testing.T) {
	now := time.Now()
	enqueued := now.Add(-90 * time.Second)
	due := now.Add(-30 * time.Second)

	beforeAge := gatherHistogram(t, "trustrove_webhook_queue_age_seconds", "delivered")
	beforeLatency := gatherHistogram(t, "trustrove_webhook_delivery_latency_seconds", "delivered")

	ObserveWebhookDeliveryTiming("delivered", enqueued, due, now)

	age := gatherHistogram(t, "trustrove_webhook_queue_age_seconds", "delivered")
	latency := gatherHistogram(t, "trustrove_webhook_delivery_latency_seconds", "delivered")
	if !age.found || !latency.found {
		t.Fatal("expected both histograms to have a delivered series")
	}
	if got := age.count - beforeAge.count; got != 1 {
		t.Errorf("queue age samples added = %v; want 1", got)
	}
	if got := age.sum - beforeAge.sum; got < 29.9 || got > 30.1 {
		t.Errorf("queue age recorded = %v s; want 30", got)
	}
	if got := latency.count - beforeLatency.count; got != 1 {
		t.Errorf("latency samples added = %v; want 1", got)
	}
	if got := latency.sum - beforeLatency.sum; got < 89.9 || got > 90.1 {
		t.Errorf("latency recorded = %v s; want 90", got)
	}
}
func TestObserveWebhookDeliveryTimingClampsNegativeDurations(t *testing.T) {
	now := time.Now()
	// A due/enqueue time in the future (clock skew) must not record a
	// negative observation.
	ObserveWebhookDeliveryTiming("retried", now.Add(time.Hour), now.Add(time.Hour), now)

	for _, name := range []string{"trustrove_webhook_queue_age_seconds", "trustrove_webhook_delivery_latency_seconds"} {
		h := gatherHistogram(t, name, "retried")
		if !h.found {
			t.Fatalf("%s has no retried series", name)
		}
		if h.sum < 0 {
			t.Errorf("%s sum = %v; want non-negative", name, h.sum)
		}
	}
}
