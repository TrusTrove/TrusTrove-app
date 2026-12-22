package api

import (
	"context"
	"net/http"
	"time"
)

// LagStatus is a snapshot of the ledger-lag readiness gate.
type LagStatus struct {
	// Observed is false until the listener has reported a lag at least once.
	Observed bool
	Lag      int64
	// MaxLag is the configured threshold; 0 means the gate is disabled.
	MaxLag int64
	// Breached is true once Lag has exceeded MaxLag continuously for the
	// sustain window.
	Breached bool
}

// ConfigureLagGate sets the maximum tolerated ledger lag and how long a breach
// must last before readiness fails. A maxLag of 0 disables the gate.
func (h *ListenerHealth) ConfigureLagGate(maxLag int64, sustain time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.maxLag = maxLag
	h.lagSustain = sustain
	h.lagBreachSince = time.Time{}
}

// ObserveLag records the latest lag between the chain tip and the listener's
// position. The breach clock starts when lag first exceeds the threshold and
// resets as soon as it drops back, so a brief spike never fails readiness.
func (h *ListenerHealth) ObserveLag(lag int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lagObserved = true
	h.lag = lag
	if h.maxLag > 0 && lag > h.maxLag {
		if h.lagBreachSince.IsZero() {
			h.lagBreachSince = h.clock()
		}
		return
	}
	h.lagBreachSince = time.Time{}
}

// LagStatus reports the current state of the lag gate.
func (h *ListenerHealth) LagStatus() LagStatus {
	h.mu.RLock()
	defer h.mu.RUnlock()
	st := LagStatus{Observed: h.lagObserved, Lag: h.lag, MaxLag: h.maxLag}
	if h.maxLag > 0 && !h.lagBreachSince.IsZero() {
		st.Breached = h.clock().Sub(h.lagBreachSince) >= h.lagSustain
	}
	return st
}

// HandleReady serves GET /ready. Readiness is unavailable (503) when the
// database or listener checks fail, or when the indexer has been further
// behind the chain than the configured maximum for the sustain window.
// Liveness (GET /health) deliberately does not look at lag, so an indexer that
// is catching up is taken out of rotation without being restarted.
func (h *APIHandler) HandleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.CheckHealth(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "unavailable",
			"reason": "listener or database unavailable",
		})
		return
	}
	st := h.ListenerHealth().LagStatus()
	body := map[string]any{"status": "ready", "max_ledger_lag": st.MaxLag}
	if st.Observed {
		body["ledger_lag"] = st.Lag
	}
	if st.Breached {
		body["status"] = "unavailable"
		body["reason"] = "ledger lag above maximum"
		writeJSON(w, http.StatusServiceUnavailable, body)
		return
	}
	writeJSON(w, http.StatusOK, body)
}
