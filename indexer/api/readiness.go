package api

import (
	"net/http"

	"trusttrove/indexer/db"
)

// HandleHealth returns liveness status independently of indexer lag.
func (h *APIHandler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if db.Pool != nil {
		if err := db.Pool.Ping(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"status": "degraded",
				"error":  "database unavailable",
			})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
	})
}

// HandleReadiness returns readiness status evaluating maximum ledger lag with sustained breach tolerance.
func (h *APIHandler) HandleReadiness(w http.ResponseWriter, r *http.Request) {
	if h.readinessGate == nil {
		writeJSON(w, http.StatusOK, map[string]interface{
			"status": "ok",
		})
		return
	}

	ready, lag, indexed, chain := h.readinessGate.IsReady()
	if !ready {
		writeJSON(w, http.StatusServiceUnavailable, map[string]interface{
			"status":        "unavailable",
			"error":         "indexer lag exceeds maximum allowed threshold",
			"lag":           lag,
			"max_lag":       h.readinessGate.cfg.MaxLedgerLag,
			"latest_indexed": indexed,
			"latest_chain":   chain,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{
		"status":         "ok",
		"lag":            lag,
		"latest_indexed":  indexed,
		"latest_chain":    chain,
	})
}
