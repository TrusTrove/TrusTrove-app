package api

import (
	"net/http"

	"trusttrove/indexer/db"
)

// HandleGetLedgerGaps serves GET /ledger-gaps: the number of unindexed ledger
// spans between processed ranges and the list itself (issue #1270). A gap
// disappears only after a successful backfill records a range covering it.
func (h *APIHandler) HandleGetLedgerGaps(w http.ResponseWriter, r *http.Request) {
	fn := h.getLedgerGapsFn
	if fn == nil {
		fn = db.GetLedgerGaps
	}
	gaps, err := fn(r.Context())
	if err != nil {
		internalError(w, r, "failed to retrieve ledger gaps", err)
		return
	}
	if gaps == nil {
		gaps = []db.LedgerGap{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"gap_count": len(gaps),
		"gaps":      gaps,
	})
}
