package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
)

var txHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

var getEventsByTxHashFnDefault = func(ctx context.Context, txHash string) ([]*db.EventLog, error) {
	return db.GetEventsByTxHash(ctx, txHash)
}

func (h *APIHandler) HandleGetEventsByTxHash(w http.ResponseWriter, r *http.Request) {
	txHash := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "hash")))
	if !txHashPattern.MatchString(txHash) {
		http.Error(w, "invalid transaction hash: must be 64 lowercase hexadecimal characters", http.StatusBadRequest)
		return
	}

	fn := h.getEventsByTxHashFn
	if fn == nil {
		fn = getEventsByTxHashFnDefault
	}
	events, err := fn(r.Context(), txHash)
	if err != nil {
		internalError(w, r, "failed to retrieve events for transaction", err)
		return
	}
	if len(events) == 0 {
		http.Error(w, "transaction not found", http.StatusNotFound)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"transaction_hash": txHash,
		"data":             events,
	})
}
