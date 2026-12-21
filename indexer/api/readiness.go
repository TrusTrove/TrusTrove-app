package api

import (
	"context"
	"net/http"
	"sync"
	"time"
)

type ReadinessChecker struct {
	maxLag             int64
	sustainedWindow    time.Duration
	getLatestLedger    func(ctx context.Context) (int64, int64, error)
	mu                 sync.Mutex
	laggingSince       *time.Time
}

func NewReadinessChecker(maxLag int64, sustainedWindow time.Duration, getLatestLedger func(context.Context) (int64, int64, error)) *ReadinessChecker {
	if maxLag <= 0 {
		maxLag = 100
	}
	if sustainedWindow <= 0 {
		sustainedWindow = 10 * time.Second
	}
	return &ReadinessChecker{
		maxLag:          maxLag,
		sustainedWindow: sustainedWindow,
		getLatestLedger: getLatestLedger,
	}
}

func (rc *ReadinessChecker) Check(ctx context.Context) (bool, int64, int64, error) {
	if rc.getLatestLedger == nil {
		return true, 0, 0, nil
	}
	networkLedger, indexedLedger, err := rc.getLatestLedger(ctx)
	if err != nil {
		return false, 0, 0, err
	}
	lag := networkLedger - indexedLedger
	if lag < 0 {
		lag = 0
	}

	rc.mu.Lock()
	defer rc.mu.Unlock()

	if lag > rc.maxLag {
		now := time.Now()
		if rc.laggingSince == nil {
			rc.laggingSince = &now
		}
		if now.Sub(*rc.laggingSince) >= rc.sustainedWindow {
			return false, networkLedger, indexedLedger, nil
		}
	} else {
		rc.laggingSince = nil
	}
	return true, networkLedger, indexedLedger, nil
}

func (h *APIHandler) HandleReadiness(w http.ResponseWriter, r *http.Request) {
	rc := h.readinessChecker
	if rc == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
		return
	}
	ok, netL, idxL, err := rc.Check(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
			"status": "unavailable",
			"error":  err.Error(),
		})
		return
	}
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]interface{}{
			"status":         "unavailable",
			"error":          "maximum ledger lag exceeded",
			"network_ledger": netL,
			"indexed_ledger": idxL,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":         "ready",
		"network_ledger": netL,
		"indexed_ledger": idxL,
	})
}
