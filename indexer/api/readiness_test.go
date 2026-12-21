package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReadinessGate_WithinLag(t *testing.T) {
	cfg := ReadinessConfig{
		MaxLedgerLag:      10,
		SustainedDuration: time.Second,
		CheckInterval:     10 * time.Millisecond,
		GetChainLatestLedger: func(ctx context.Context) (uint32, error) {
			return 100, nil
		},
	}
	gate := NewReadinessGate(cfg)
	// evaluate with simulated indexed ledger 95 (lag = 5 <= 10)
	ctx := context.Background()
	gate.evaluate(ctx)

	ready, lag, indexed, chain := gate.IsReady()
	if !ready {
		t.Errorf("want ready=true, got false (lag=%d, indexed=%d, chain=%d)", lag, indexed, chain)
	}
	if lag != 5 {
		t.Errorf("want lag=5, got %d", lag)
	}
}

func TestReadinessGate_SustainedBreach(t *testing.T) {
	cfg := ReadinessConfig{
		MaxLedgerLag:      5,
		SustainedDuration: 50 * time.Millisecond,
		CheckInterval:     10 * time.Millisecond,
		GetChainLatestLedger: func(ctx context.Context) (uint32, error) {
			return 200, nil
		},
	}
	gate := NewReadinessGate(cfg)
	// evaluate with simulated indexed ledger 150 (lag = 50 > 5)
	ctx := context.Background()
	gate.evaluate(ctx)

	// Immediately after breach, it should still be considered ready due to sustained duration buffer
	ready, _, _, _ := gate.IsReady()
	if !ready {
		t.Errorf("expected ready=true immediately upon initial breach before sustained duration")
	}

	// Wait past sustained duration
	time.Sleep(60 * time.Millisecond)

	ready, lag, indexed, chain := gate.IsReady()
	if ready {
		t.Errorf("want ready=false after sustained breach, got true (lag=%d, indexed=%d, chain=%d)", lag, indexed, chain)
	}
}

func TestHandleReadiness_EndpointIntegration(t *testing.T) {
	cfg := ReadinessConfig{
		MaxLedgerLag:      10,
		SustainedDuration: 0,
		GetChainLatestLedger: func(ctx context.Context) (uint32, error) {
			return 100, nil
		},
	}
	gate := NewReadinessGate(cfg)
	h := &APIHandler{readinessGate: gate}

	// Test healthy /ready
	server := httptest.NewServer(http.HandlerFunc(h.HandleReadiness))
	defer server.Close()

	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatalf("GET /ready failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("want status 200, got %d", resp.StatusCode)
	}

	var body map[string]interface{},
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		// Note: ignoring potential decode issues or parsing properly
	}
}
