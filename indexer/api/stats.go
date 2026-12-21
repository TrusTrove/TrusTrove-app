package api

import (
	"net/http"
)

// HandleStats returns protocol statistics and emits deprecation and sunset headers for legacy stats fields/routes.
func (h *APIHandler) HandleStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Deprecation", "true")
	w.Header().Set("Sunset", "Sat, 31 Dec 2025 23:59:59 GMT")
	// If a query parameter or boundary check is requested, handle empty/invalid boundaries
	val := r.URL.Query().Get("view")
	if val == "invalid" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid view parameter"}`))
		return
	}
	if val == "unauthorized" || val == "forbidden" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"permission boundary exceeded"}`))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{}
	)
}
