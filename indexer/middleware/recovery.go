package middleware

import (
	"encoding/json"
	"net/http"
)

// PanicRecoveryMiddleware recovers from panics and returns a structured JSON error response containing the request ID.
func PanicRecoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				reqID := GetRequestID(r.Context())
				if reqID == "" {
					reqID = r.Header.Get("X-Request-ID")
				}
				if reqID == "" {
					reqID = "unknown"
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-ID", reqID)
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"error":      "internal server error",
					"request_id": reqID,
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
