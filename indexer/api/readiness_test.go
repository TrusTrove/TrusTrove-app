package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReadinessChecker_Healthy(t *testing.T) {
	rc := NewReadinessChecker(10, 50*time.Millisecond, func(ctx context.Context) (int64, int64, error) {
		return 100, 95, nil
	})
	ok, _, _, err := rc.Check(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Errorf("want ready, got unavailable")
	}
}

func TestReadinessChecker_SustainedLagBecomesUnavailable(t *testing.T) {
	rc := NewReadinessChecker(10, 20*time.Millisecond, func(ctx context.Context) (int64, int64, error) {
		return 200, 150, nil
	})
	ok, _, _, _ := rc.Check(context.Background())
	if !ok {
		t.Errorf("should not be unavailable instantly before sustained window")
	}
	time.Sleep(30 * time.Millisecond)
	ok, _, _, _ = rc.Check(context.Background())
	if ok {
		t.Errorf("want unavailable after sustained lag breach, got ready")
	}
}

func TestHandleReadinessEndpoint(t *testing.T) {
	rc := NewReadinessChecker(10, 10*time.Millisecond, func(ctx context.Context) (int64, int64, error) {
		return 100, 90, nil
	})
	h := &APIHandler{readinessChecker: rc}
	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()
	h.HandleReadiness(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("want status 200, got %d", rec.Code)
	}
}
