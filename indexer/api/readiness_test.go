package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func readyTestRouter(t *testing.T, h *APIHandler) http.Handler {
	t.Helper()
	router, stop := NewRouter(h)
	t.Cleanup(stop)
	return router
}

func newReadyHandler(t *testing.T, maxLag int64, sustain time.Duration) (*APIHandler, *time.Time) {
	t.Helper()
	h := newTestHandler(t)
	h.dbHealthChecker = func(context.Context) error { return nil }
	h.listenerHealth = NewListenerHealth()
	now := time.Unix(1_700_000_000, 0)
	h.listenerHealth.now = func() time.Time { return now }
	h.listenerHealth.ConfigureLagGate(maxLag, sustain)
	h.listenerHealth.MarkStarted()
	return h, &now
}

func getReady(t *testing.T, router http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	return rr
}

func TestReady_OKWhenLagWithinLimit(t *testing.T) {
	h, _ := newReadyHandler(t, 10, time.Minute)
	h.listenerHealth.ObserveLag(4)

	rr := getReady(t, readyTestRouter(t, h))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"ledger_lag":4`) {
		t.Fatalf("expected ledger_lag in body, got %s", rr.Body.String())
	}
}

func TestReady_OKBeforeFirstLagObservation(t *testing.T) {
	h, _ := newReadyHandler(t, 10, time.Minute)

	rr := getReady(t, readyTestRouter(t, h))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), `"ledger_lag"`) {
		t.Fatalf("unobserved lag must not be reported, got %s", rr.Body.String())
	}
}

func TestReady_BreachOnlyFailsAfterSustainWindow(t *testing.T) {
	h, now := newReadyHandler(t, 10, time.Minute)
	router := readyTestRouter(t, h)

	h.listenerHealth.ObserveLag(50)
	if rr := getReady(t, router); rr.Code != http.StatusOK {
		t.Fatalf("fresh breach: status = %d, want 200", rr.Code)
	}

	*now = now.Add(59 * time.Second)
	h.listenerHealth.MarkHeartbeat()
	h.listenerHealth.ObserveLag(55)
	if rr := getReady(t, router); rr.Code != http.StatusOK {
		t.Fatalf("breach shorter than window: status = %d, want 200", rr.Code)
	}

	*now = now.Add(2 * time.Second)
	h.listenerHealth.MarkHeartbeat()
	h.listenerHealth.ObserveLag(60)
	rr := getReady(t, router)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("sustained breach: status = %d, want 503; body %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "ledger lag above maximum") {
		t.Fatalf("expected lag reason, got %s", rr.Body.String())
	}
}

func TestReady_RecoversWhenLagDropsAndResetsBreachClock(t *testing.T) {
	h, now := newReadyHandler(t, 10, time.Minute)
	router := readyTestRouter(t, h)

	h.listenerHealth.ObserveLag(50)
	*now = now.Add(2 * time.Minute)
	h.listenerHealth.MarkHeartbeat()
	if rr := getReady(t, router); rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rr.Code)
	}

	h.listenerHealth.ObserveLag(3)
	if rr := getReady(t, router); rr.Code != http.StatusOK {
		t.Fatalf("after catching up: status = %d, want 200", rr.Code)
	}

	// A new spike starts a fresh breach window rather than reusing the old one.
	h.listenerHealth.ObserveLag(80)
	if rr := getReady(t, router); rr.Code != http.StatusOK {
		t.Fatalf("new spike: status = %d, want 200", rr.Code)
	}
}

func TestReady_ZeroMaxLagDisablesGate(t *testing.T) {
	h, now := newReadyHandler(t, 0, time.Second)
	h.listenerHealth.ObserveLag(1_000_000)
	*now = now.Add(time.Hour)
	h.listenerHealth.MarkHeartbeat()

	if rr := getReady(t, readyTestRouter(t, h)); rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with gate disabled", rr.Code)
	}
}

func TestReady_UnavailableWhenDependencyFails(t *testing.T) {
	h, _ := newReadyHandler(t, 10, time.Minute)
	h.dbHealthChecker = func(context.Context) error { return context.DeadlineExceeded }

	rr := getReady(t, readyTestRouter(t, h))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "deadline") {
		t.Fatalf("raw error must not leak, got %s", rr.Body.String())
	}
}

// Liveness must stay independent of the lag gate.
func TestHealth_IgnoresLagBreach(t *testing.T) {
	h, now := newReadyHandler(t, 10, time.Second)
	router := readyTestRouter(t, h)
	h.listenerHealth.ObserveLag(500)
	*now = now.Add(10 * time.Second)
	h.listenerHealth.MarkHeartbeat()

	if rr := getReady(t, router); rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("/ready status = %d, want 503", rr.Code)
	}
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("/health status = %d, want 200 despite lag", rr.Code)
	}
}
