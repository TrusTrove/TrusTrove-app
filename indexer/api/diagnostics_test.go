package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"trusttrove/indexer/config"
	"trusttrove/indexer/db"
)

const testOperatorToken = "operator-token-for-tests"

func diagnosticsHandler(t *testing.T, token string) *APIHandler {
	t.Helper()
	h := readonlyTestHandler(t, func(c *config.Config) {
		c.OperatorToken = token
		c.RateLimitRPS = 100
	})
	h.dbHealthChecker = func(context.Context) error { return nil }
	prevWM, prevAge := diagGetWatermarkFn, diagQueueAgeFn
	diagGetWatermarkFn = func(context.Context) (*db.IndexerWatermark, error) {
		return &db.IndexerWatermark{ProcessedLedger: 4242}, nil
	}
	diagQueueAgeFn = func(context.Context) (int64, error) { return 17, nil }
	t.Cleanup(func() { diagGetWatermarkFn, diagQueueAgeFn = prevWM, prevAge })
	return h
}

func getDiagnostics(t *testing.T, h *APIHandler, query, auth string) *httptest.ResponseRecorder {
	t.Helper()
	router, stop := NewRouter(h)
	t.Cleanup(stop)
	req := httptest.NewRequest(http.MethodGet, "/diagnostics"+query, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func TestDiagnostics_OperatorSeesComponentsLedgerAndQueueAge(t *testing.T) {
	h := diagnosticsHandler(t, testOperatorToken)
	h.ListenerHealth().MarkStarted()
	h.ListenerHealth().ObserveLag(2)

	rr := getDiagnostics(t, h, "", "Bearer "+testOperatorToken)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{`"database":"ok"`, `"listener":"ok"`, `"rpc":"ok"`, `"last_processed_ledger":4242`, `"queue_age_seconds":17`, `"webhook_retention"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, testOperatorToken) || strings.Contains(body, h.cfg.JWTSecret) {
		t.Errorf("response leaks a secret: %s", body)
	}
}

func TestDiagnostics_FilterByComponent(t *testing.T) {
	h := diagnosticsHandler(t, testOperatorToken)
	rr := getDiagnostics(t, h, "?component=database", "Bearer "+testOperatorToken)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `"database":"ok"`) || strings.Contains(body, `"listener"`) || strings.Contains(body, `"rpc"`) {
		t.Errorf("filter not applied: %s", body)
	}
}

func TestDiagnostics_ReportsDownAndUnknown(t *testing.T) {
	h := diagnosticsHandler(t, testOperatorToken)
	h.dbHealthChecker = func(context.Context) error { return errors.New("dial tcp 10.0.0.5:5432: password=hunter2") }

	rr := getDiagnostics(t, h, "", "Bearer "+testOperatorToken)
	body := rr.Body.String()
	for _, want := range []string{`"database":"down"`, `"listener":"down"`, `"rpc":"unknown"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, "hunter2") || strings.Contains(body, "10.0.0.5") {
		t.Errorf("raw error text leaked: %s", body)
	}
}

func TestDiagnostics_RejectsInvalidComponent(t *testing.T) {
	h := diagnosticsHandler(t, testOperatorToken)
	rr := getDiagnostics(t, h, "?component=bogus", "Bearer "+testOperatorToken)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rr.Code)
	}
}

func TestDiagnostics_PermissionBoundary(t *testing.T) {
	h := diagnosticsHandler(t, testOperatorToken)
	for name, auth := range map[string]string{
		"missing":      "",
		"wrong token":  "Bearer nope",
		"wrong scheme": "Basic " + testOperatorToken,
		"empty bearer": "Bearer ",
	} {
		if rr := getDiagnostics(t, h, "", auth); rr.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, rr.Code)
		}
	}
	// With no OPERATOR_TOKEN configured the endpoint is closed to everyone,
	// even to a request sending an empty or arbitrary bearer value.
	closed := diagnosticsHandler(t, "")
	for _, auth := range []string{"", "Bearer ", "Bearer anything"} {
		if rr := getDiagnostics(t, closed, "", auth); rr.Code != http.StatusUnauthorized {
			t.Errorf("unset token, auth %q: status = %d, want 401", auth, rr.Code)
		}
	}
}
