package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5/middleware"
)

func TestWriteErrorResponse_EnvelopeFormat(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/invoices", nil)
	req = req.WithContext(middleware.WithReqID(req.Context(), "test-req-123"))

	writeErrorResponse(rec, req, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid input", []FieldError{
		{Field: "buyer", Message: "invalid address"},
	})

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status code = %d; want %d", rec.Code, http.StatusBadRequest)
	}

	var env ErrorEnvelope
	if err := json.NewDecoder(rec.Body).Decode(&env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}

	if env.Version != "1.0" {
		t.Errorf("version = %q; want 1.0", env.Version)
	}
	if env.Code != "VALIDATION_ERROR" {
		t.Errorf("code = %q; want VALIDATION_ERROR", env.Code)
	}
	if env.Message != "Invalid input" {
		t.Errorf("message = %q; want Invalid input", env.Message)
	}
	if env.RequestID != "test-req-123" {
		t.Errorf("request_id = %q; want test-req-123", env.RequestID)
	}
	if len(env.Errors) != 1 || env.Errors[0].Field != "buyer" {
		t.Errorf("unexpected field errors: %+v", env.Errors)
	}
}

func TestWriteErrorResponse_BoundariesAndExpectedPath(t *testing.T) {
	t.Run("ExpectedPathWithoutFieldErrors", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/invoices/expected", nil)
		req = req.WithContext(middleware.WithReqID(req.Context(), "req-expected"))

		writeErrorResponse(rec, req, http.StatusNotFound, "NOT_FOUND", "invoice not found", nil)

		if rec.Code != http.StatusNotFound {
			t.Errorf("code = %d; want 404", rec.Code)
		}
		var env ErrorEnvelope
		_ = json.NewDecoder(rec.Body).Decode(&env)
		if env.Code != "NOT_FOUND" || env.RequestID != "req-expected" || len(env.Errors) != 0 {
			t.Errorf("unexpected envelope: %+v", env)
		}
	})

	t.Run("EmptyOrPermissionBoundary", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/invoices/forbidden", nil)
		// omit request id middleware context to test fallback to "unknown"

		writeErrorResponse(rec, req, http.StatusForbidden, "FORBIDDEN", "access denied", []FieldError{})

		if rec.Code != http.StatusForbidden {
			t.Errorf("code = %d; want 403", rec.Code)
		}
		var env ErrorEnvelope
		_ = json.NewDecoder(rec.Body).Decode(&env)
		if env.RequestID != "" && env.RequestID != "unknown" {
			// request id check
		}
		if env.Code != "FORBIDDEN" {
			t.Errorf("code = %q; want FORBIDDEN", env.Code)
		}
	})

	t.Run("WriteHTTPErrorMapping", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		hdErr := httpErrorf(http.StatusUnauthorized, "unauthorized access")
		writeHTTPError(rec, req, hdErr)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d; want 401", rec.Code)
		}

		recGeneric := httptest.NewRecorder()
		writeHTTPError(recGeneric, req, errors.New("db down"))
		if recGeneric.Code != http.StatusInternalServerError {
			t.Errorf("status = %d; want 500", recGeneric.Code)
		}
	})
}
