package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"trusttrove/indexer/db"
	"trusttrove/indexer/retention"
)

// Component status values reported by GET /diagnostics.
const (
	diagOK       = "ok"
	diagDown     = "down"
	diagUnknown  = "unknown"
	diagDegraded = "degraded"
)

var diagnosticsComponents = []string{"database", "rpc", "listener"}

// Package-level hooks so handler tests run without a database.
var (
	diagGetWatermarkFn = db.GetIndexerWatermark
	diagQueueAgeFn     = db.GetOldestPendingWebhookDeliveryAgeSeconds
)

// operatorAuthorized reports whether the request carries the configured
// operator bearer token. An unset OPERATOR_TOKEN disables the endpoint: no
// request can be authorized.
func operatorAuthorized(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

type retentionDiagnostics struct {
	Enabled       bool    `json:"enabled"`
	RetentionDays int     `json:"retention_days"`
	LastRunAt     *string `json:"last_run_at"`
	LastDeleted   *int64  `json:"last_deleted"`
	LastError     *string `json:"last_error"`
}

// HandleDiagnostics serves GET /diagnostics (operator-only): per-component
// status, last processed ledger, queue age and webhook retention state. The
// optional `component` query parameter (comma-separated or repeated) limits
// which component statuses are returned. Responses never include secrets,
// URLs, or raw error text.
func (h *APIHandler) HandleDiagnostics(w http.ResponseWriter, r *http.Request) {
	if !operatorAuthorized(r, h.cfg.OperatorToken) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="diagnostics"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "operator authorization required"})
		return
	}

	selected := map[string]bool{}
	for _, raw := range r.URL.Query()["component"] {
		for _, c := range strings.Split(raw, ",") {
			c = strings.ToLower(strings.TrimSpace(c))
			if c == "" {
				continue
			}
			valid := false
			for _, known := range diagnosticsComponents {
				if c == known {
					valid = true
				}
			}
			if !valid {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown component; use database, rpc or listener"})
				return
			}
			selected[c] = true
		}
	}
	want := func(c string) bool { return len(selected) == 0 || selected[c] }

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	components := map[string]string{}
	if want("database") {
		if err := h.dbHealthChecker(ctx); err != nil {
			components["database"] = diagDown
		} else {
			components["database"] = diagOK
		}
	}
	lh := h.ListenerHealth()
	if want("listener") {
		if lh.IsHealthy() {
			components["listener"] = diagOK
		} else {
			components["listener"] = diagDown
		}
	}
	if want("rpc") {
		// The listener polls the Soroban RPC; an observed ledger lag proves a
		// recent successful RPC round trip. Before the first observation the
		// status is unknown rather than guessed healthy.
		switch {
		case !lh.LagStatus().Observed:
			components["rpc"] = diagUnknown
		case lh.LagStatus().Breached:
			components["rpc"] = diagDegraded
		default:
			components["rpc"] = diagOK
		}
	}

	resp := map[string]any{"components": components}

	if wm, err := diagGetWatermarkFn(ctx); err == nil && wm != nil {
		resp["last_processed_ledger"] = wm.ProcessedLedger
	} else {
		resp["last_processed_ledger"] = nil
	}
	if age, err := diagQueueAgeFn(ctx); err == nil {
		resp["queue_age_seconds"] = age
	} else {
		resp["queue_age_seconds"] = nil
	}

	ret := retentionDiagnostics{Enabled: h.cfg.WebhookRetentionDays > 0, RetentionDays: h.cfg.WebhookRetentionDays}
	if run := retention.LastRetentionRun(); run != nil && ret.Enabled {
		at := run.At.UTC().Format(time.RFC3339)
		ret.LastRunAt = &at
		if run.Err != nil {
			msg := "retention run failed; see indexer logs"
			ret.LastError = &msg
		} else {
			total := run.Deleted.Total()
			ret.LastDeleted = &total
		}
	}
	resp["webhook_retention"] = ret

	writeJSON(w, http.StatusOK, resp)
}
