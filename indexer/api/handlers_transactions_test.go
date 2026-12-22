package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
)

func TestHandleGetEventsByTxHash(t *testing.T) {
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	tests := []struct {
		name       string
		hash       string
		withData   bool
		wantStatus int
	}{
		{"invalid hash", "bad", false, http.StatusBadRequest},
		{"not found", hash, false, http.StatusNotFound},
		{"found", hash, true, http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := readonlyTestHandler(t)
			h.getEventsByTxHashFn = func(_ context.Context, got string) ([]*db.EventLog, error) {
				if got != hash {
					t.Fatalf("hash=%q", got)
				}
				if tt.withData {
					return []*db.EventLog{{ID: 1, EventID: "evt", EventType: "invoice.created"}}, nil
				}
				return nil, nil
			}
			req := withURLParams(httptest.NewRequest(http.MethodGet, "/transactions/"+tt.hash, nil), map[string]string{"hash": tt.hash})
			rr := httptest.NewRecorder()
			h.HandleGetEventsByTxHash(rr, req)
			if rr.Code != tt.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", rr.Code, tt.wantStatus, rr.Body.String())
			}
			if tt.wantStatus == http.StatusOK && !strings.Contains(rr.Body.String(), "\"transaction_hash\"") {
				t.Fatalf("missing transaction_hash in body: %s", rr.Body.String())
			}
		})
	}
}

var _ = chi.URLParam
