package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"trusttrove/indexer/config"
	"trusttrove/indexer/db"
	"trusttrove/indexer/soroban"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

type APIHandler struct {
	cfg             *config.Config
	serverKP        *keypair.Full
	submitMu        sync.Mutex
	seqMgr          sequenceManager
	statsMu         sync.RWMutex
	statsData       *db.ProtocolStats
	statsCached     time.Time
	respCache       *TTLCache
	listenerHealth  *ListenerHealth
	dbHealthChecker func(context.Context) error

	// dependency-injectable storage and contract readers. Defaults are wired
	// in NewAPIHandler so production behavior is unchanged; tests in this
	// package can override individual fields to avoid requiring a live DB
	// or Soroban RPC.
	getInvoiceByIDFn              func(context.Context, string) (*db.DbInvoice, error)
	getPoolStatsFn                func(context.Context) (*db.DbPoolStats, error)
	getPoolSnapshotsFn            func(context.Context, int) ([]*db.DbPoolSnapshotHistory, error)
	getPoolExposureByIssuerFn     func(context.Context) ([]*db.PoolExposureByIssuer, error)
	getRecentEventsFn             func(context.Context, int, string) ([]*db.EventLog, error)
	getRecentEventsPageFn         func(context.Context, int, string, *db.EventCursor) ([]*db.EventLog, string, error)
	getInvoiceEventsFn            func(context.Context, string) ([]*db.EventLog, error)
	getIndexerWatermarkFn         func(context.Context) (*db.IndexerWatermark, error)
	getEventsByTxHashFn           func(context.Context, string) ([]*db.EventLog, error)
	getProtocolStatsFn            func(context.Context) (*db.ProtocolStats, error)
	patchInvoiceStatusFn          func(context.Context, string, string) error
	storeInvoiceDocumentHashFn    func(context.Context, string, string) error
	getInvoiceIDsByDocumentHashFn func(context.Context, string) ([]string, error)
	getPartyHistoryFn             func(context.Context, string, int64) (*db.PartyHistory, error)
	exportInvoicesForIssuerFn     func(context.Context, string, string, string) ([]*db.DbInvoice, error)
	getIssuerAgingFn              func(context.Context, string, int64) (*db.ReceivablesAgingSummary, error)
	getPoolExposureByBuyerFn      func(context.Context, int64) (*db.BuyerExposureResponse, error)
	getPoolMaturityLadderFn       func(context.Context, int64) (*db.MaturityLadderResponse, error)
	getLPCashFlowFn               func(context.Context, string, *db.LPCashFlowCursor, int) (*db.LPCashFlowResponse, error)
	getLedgerGapsFn               func(context.Context) ([]db.LedgerGap, error)
	readContractFn                func(ctx context.Context, rpcURL string, contractID string, method string, args []xdr.ScVal, serverKP *keypair.Full) (xdr.ScVal, error)
}

func NewAPIHandler(cfg *config.Config) (*APIHandler, error) {
	kp, err := GetServerKeypair(cfg.ServerSeed)
	if err != nil {
		return nil, fmt.Errorf("invalid server seed: %w", err)
	}
	h := &APIHandler{
		cfg:             cfg,
		serverKP:        kp,
		respCache:       NewTTLCache(),
		listenerHealth:  NewListenerHealth(time.Duration(cfg.IndexerPollIntervalMs) * time.Millisecond),
		dbHealthChecker: defaultDBHealthChecker,
		getInvoiceByIDFn: func(ctx context.Context, id string) (*db.DbInvoice, error) {
			return db.GetInvoiceByID(ctx, db.Pool, id)
		},
		getPoolStatsFn:            db.GetPoolStats,
		getPoolSnapshotsFn:        db.GetPoolSnapshotHistory,
		getPoolExposureByIssuerFn: db.GetActivePoolExposureByIssuer,
		getRecentEventsFn:         db.GetRecentEvents,
		getRecentEventsPageFn:     db.GetRecentEventsPage,
		getInvoiceEventsFn:        db.GetInvoiceEvents,
		getIndexerWatermarkFn:     db.GetIndexerWatermark,
		getEventsByTxHashFn:       getEventsByTxHashFnDefault,
		getProtocolStatsFn:        db.GetProtocolStats,
		patchInvoiceStatusFn: func(ctx context.Context, id, status string) error {
			return db.UpdateInvoiceStatus(ctx, db.Pool, id, status)
		},
		storeInvoiceDocumentHashFn: func(ctx context.Context, id, hash string) error {
			return db.StoreInvoiceDocumentHash(ctx, db.Pool, id, hash)
		},
		getInvoiceIDsByDocumentHashFn: func(ctx context.Context, hash string) ([]string, error) {
			return db.GetInvoiceIDsByDocumentHash(ctx, db.Pool, hash)
		},
		getPartyHistoryFn: func(ctx context.Context, address string, now int64) (*db.PartyHistory, error) {
			return db.GetPartyHistory(ctx, db.Pool, address, now)
		},
		exportInvoicesForIssuerFn: exportInvoicesForIssuerFn,
		getIssuerAgingFn: func(ctx context.Context, issuer string, asOf int64) (*db.ReceivablesAgingSummary, error) {
			return db.GetIssuerReceivablesAging(ctx, db.Pool, issuer, asOf)
		},
		getPoolExposureByBuyerFn: func(ctx context.Context, asOf int64) (*db.BuyerExposureResponse, error) {
			return db.GetPoolExposureByBuyer(ctx, db.Pool, asOf)
		},
		getPoolMaturityLadderFn: func(ctx context.Context, asOf int64) (*db.MaturityLadderResponse, error) {
			return db.GetPoolMaturityLadder(ctx, db.Pool, asOf)
		},
		getLPCashFlowFn: func(ctx context.Context, address string, after *db.LPCashFlowCursor, limit int) (*db.LPCashFlowResponse, error) {
			return db.GetLPCashFlow(ctx, db.Pool, address, after, limit)
		},
		getLedgerGapsFn: func(ctx context.Context) ([]db.LedgerGap, error) {
			return db.GetGaps(ctx, db.Pool)
		},
		readContractFn: soroban.ReadContract,
	}

	// Stamp every event response with the network the indexer is reading, so
	// consumers get full provenance (network, contract, ledger, tx, event id).
	np := cfg.NetworkPassphrase
	h.getRecentEventsFn = stampEvents(h.getRecentEventsFn, np)
	h.getInvoiceEventsFn = stampInvoiceEvents(h.getInvoiceEventsFn, np)
	h.getEventsByTxHashFn = stampInvoiceEvents(h.getEventsByTxHashFn, np)
	page := h.getRecentEventsPageFn
	h.getRecentEventsPageFn = func(ctx context.Context, limit int, issuer string, after *db.EventCursor) ([]*db.EventLog, string, error) {
		events, next, err := page(ctx, limit, issuer, after)
		setNetworkPassphrase(events, np)
		return events, next, err
	}
	return h, nil
}

func setNetworkPassphrase(events []*db.EventLog, passphrase string) {
	for _, ev := range events {
		if ev != nil {
			ev.NetworkPassphrase = passphrase
		}
	}
}

func stampEvents(fn func(context.Context, int, string) ([]*db.EventLog, error), np string) func(context.Context, int, string) ([]*db.EventLog, error) {
	return func(ctx context.Context, limit int, issuer string) ([]*db.EventLog, error) {
		events, err := fn(ctx, limit, issuer)
		setNetworkPassphrase(events, np)
		return events, err
	}
}

func stampInvoiceEvents(fn func(context.Context, string) ([]*db.EventLog, error), np string) func(context.Context, string) ([]*db.EventLog, error) {
	return func(ctx context.Context, key string) ([]*db.EventLog, error) {
		events, err := fn(ctx, key)
		setNetworkPassphrase(events, np)
		return events, err
	}
}

func GetServerKeypair(seed string) (*keypair.Full, error) {
	if strings.TrimSpace(seed) == "" {
		return nil, fmt.Errorf("empty server seed")
	}
	return keypair.ParseFull(seed)
}

// writeJSON sets the Content-Type header, writes the status code, encodes v as
// JSON, and logs any encoding error at WARN level.
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("failed to encode JSON response", "error", err)
	}
}

// httpError pairs a client-facing message with the status code it should be
// served under. It lets the handler helpers in this package report failures
// without holding a http.ResponseWriter, which keeps them unit-testable.
type httpError struct {
	status  int
	message string
}

func (e *httpError) Error() string { return e.message }

// Status returns the HTTP status code this error should be served under.
func (e *httpError) Status() int { return e.status }

// httpErrorf builds an httpError with a formatted message.
func httpErrorf(status int, format string, args ...interface{}) *httpError {
	return &httpError{status: status, message: fmt.Sprintf(format, args...)}
}

// internalError logs the full error server-side and responds with a generic,
// client-safe message. Raw error text from the database, Soroban RPC or any
// other backend can disclose internals (table and constraint names,
// connection strings, or an RPC URL carrying a provider API key), so it must
// never reach the response body — operators correlate via the request ID and
// the log entry instead.
func internalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	slog.ErrorContext(r.Context(), msg,
		"error", err,
		"request_id", middleware.GetReqID(r.Context()),
		"method", r.Method,
		"path", r.URL.Path,
	)
	http.Error(w, msg+" (request id: "+middleware.GetReqID(r.Context())+")", http.StatusInternalServerError)
}

// writeHTTPError serves err as a plain-text error response, using the status
// code carried by an *httpError. Only httpError values reach the client; any
// other error is a potential leak of backend internals, so it is logged and
// answered with a generic 500 message instead of err.Error().
func writeHTTPError(w http.ResponseWriter, r *http.Request, err error) {
	var he *httpError
	if errors.As(err, &he) {
		http.Error(w, he.message, he.status)
		return
	}
	internalError(w, r, "internal server error", err)
}

func (h *APIHandler) ListenerHealth() *ListenerHealth {
	if h.listenerHealth == nil {
		var pollInterval time.Duration
		if h.cfg != nil {
			pollInterval = time.Duration(h.cfg.IndexerPollIntervalMs) * time.Millisecond
		}
		h.listenerHealth = NewListenerHealth(pollInterval)
	}
	return h.listenerHealth
}

func (h *APIHandler) CheckHealth(ctx context.Context) error {
	if h.dbHealthChecker != nil {
		if err := h.dbHealthChecker(ctx); err != nil {
			return fmt.Errorf("database health check failed: %w", err)
		}
	}
	if h.ListenerHealth() != nil && !h.ListenerHealth().IsHealthy() {
		return fmt.Errorf("listener is not healthy")
	}
	return nil
}

// NewRouter wires up all sub-routers and returns a ready-to-serve chi.Router.
func NewRouter(h *APIHandler) (*chi.Mux, func()) {
	mux := chi.NewMux()

	// Global middleware
	mux.Use(middleware.RequestID)
	mux.Use(middleware.Logger)
	mux.Use(middleware.Recoverer)

	// Health & readiness
	mux.Get("/health", handleHealth(h))
	mux.Get("/ready", handleReady(h))

	// Ledger gap detection (Issue #1270)
	mux.Route("/v1/ledger-gaps", func(r chi.Router) {
		r.Use(middleware.BasicAuth(map[string]string{
			h.cfg.MonitorUsername: h.cfg.MonitorPassword,
		}))
		r.Get("/count", handleLedgerGapCount(h))
		r.Get("/list", handleLedgerGapList(h))
	})

	cleanup := func() {}
	return mux, cleanup
}

// handleLedgerGapCount returns the current number of unfilled ledger gaps.
func handleLedgerGapCount(h *APIHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		gaps, err := h.getLedgerGapsFn(r.Context())
		if err != nil {
			internalError(w, r, "failed to fetch ledger gaps", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"count":   len(gaps),
			"gaps":    gaps,
			"message": "gaps will be cleared after successful backfill",
		})
	}
}

// handleLedgerGapList returns the full list of unfilled ledger gaps.
func handleLedgerGapList(h *APIHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		gaps, err := h.getLedgerGapsFn(r.Context())
		if err != nil {
			internalError(w, r, "failed to fetch ledger gaps", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"gaps":   gaps,
			"total":  len(gaps),
			"message": "each gap will be cleared after successful backfill",
		})
	}
}

// handleHealth returns a simple liveness check.
func handleHealth(h *APIHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// handleReady checks readiness: DB connectivity and listener health.
func handleReady(h *APIHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		if err := h.CheckHealth(ctx); err != nil {
			http.Error(w, "not ready: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
}
