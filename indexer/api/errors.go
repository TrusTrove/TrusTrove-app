package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
)

// FieldError describes one invalid request field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ErrorEnvelope is the versioned problem-details body returned by endpoints
// that have been migrated to the consistent error format.
type ErrorEnvelope struct {
	Version   string       `json:"version"`
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	RequestID string       `json:"request_id"`
	Errors    []FieldError `json:"errors,omitempty"`
}

func writeErrorResponse(w http.ResponseWriter, r *http.Request, status int, code string, message string, fieldErrors []FieldError) {
	reqID := middleware.GetReqID(r.Context())
	if reqID == "" {
		reqID = "unknown"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorEnvelope{
		Version:   "1.0",
		Code:      code,
		Message:   message,
		RequestID: reqID,
		Errors:    fieldErrors,
	})
}
