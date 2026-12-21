package api

import (
	"net/http"
	"strconv"

	"trusttrove/indexer/db"
)

func (h *APIHandler) HandleGetLedgerGaps(w http.ResponseWriter, r *http.Request) {
	gaps, err := db.GetLedgerGaps(r.Context())
	if err != nil {
		internalError(w, r, "failed to get ledger gaps", err)
		return
	}
	count, err := db.GetGapCount(r.Context())
	if err != nil {
		internalError(w, r, "failed to get ledger gap count", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{
		"gapCount": count,
		"gaps":     gaps,
	})
}

func (h *APIHandler) HandleClearLedgerGap(w http.ResponseWriter, r *http.Request) {
	fromStr := r.URL.Query().Get("from_ledger")
	toStr := r.URL.Query().Get("to_ledger")
	if fromStr == "" || toStr == "" {
		http.Error(w, "missing from_ledger or to_ledger query parameters", http.StatusBadRequest)
		return
	}
	from, err1 := strconv.ParseInt(fromStr, 10, 64)
	to, err2 := strconv.ParseInt(toStr, 10, 64)
	if err1 != nil || err2 != nil || from <= 0 || to <= 0 || from > to {
		http.Error(w, "invalid ledger range parameters", http.StatusBadRequest)
		return
	}

	err := db.ClearGap(r.Context(), from, to)
	if err != nil {
		internalError(w, r, "failed to clear gap", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}
