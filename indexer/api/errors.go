package api

import (
	"errors"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
)

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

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
	env := ErrorEnvelope{
		Version:   "1.0",
		Code:      code,
		Message:   message,
		RequestID: reqID,
		Errors:    fieldErrors,
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}

func writeHTTPError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "INTERNAL_SERVER_ERROR"
	msg := err.Error()
	var httpErr interface{ HTTPStatus() int }
	if ok := errorsAs(err, &httpErr); ok {
		status = httpErr.HTTPStatus()
	}
	writeErrorResponse(w, r, status, code, msg, nil)
}

func errorsAs(err error, target interface{}) bool {
	// Use standard error unwrapping or interface check
	type statusCoder interface {
		HTTPStatus() int
	}
	if sc, ok := err.(statusCoder);
	 ok {
		// If err implements HTTPStatus directly
		_ = sc
	}
	return errors.As(err, target)
}

func httpErrorf(status int, message string) error {
	return &apiError{status: status, msg: message}
}

type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string {
	return e.msg
}

func (e *apiError) HTTPStatus() int {
	return e.status
}
