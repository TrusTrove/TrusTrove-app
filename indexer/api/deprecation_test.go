package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"trusttrove/indexer/config"
	"trusttrove/indexer/db"
)

func TestDeprecatedRoute_SetsStandardHeaders(t *testing.T) {
	deprecatedAt := time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)
	sunset := time.Date(2027, time.July, 1, 0, 0, 0, 0, time.UTC)
	called := false
	h := DeprecatedRoute(deprecatedAt, sunset, "/new")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusTeapot)
	}))

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/old", nil))

	if !called || rr.Code != http.StatusTeapot {
		t.Fatalf("wrapped handler must still run, called=%v code=%d", called, rr.Code)
	}
	if got, want := rr.Header().Get("Deprecation"), "@"+strconv.FormatInt(deprecatedAt.Unix(), 10); got != want {
		t.Errorf("Deprecation = %q, want %q", got, want)
	}
	if got, want := rr.Header().Get("Sunset"), "Thu, 01 Jul 2027 00:00:00 GMT"; got != want {
		t.Errorf("Sunset = %q, want %q", got, want)
	}
	if got, want := rr.Header().Get("Link"), `</new>; rel="successor-version"`; got != want {
		t.Errorf("Link = %q, want %q", got, want)
	}
}

func TestLegacySunsetFollowsDeprecationPolicy(t *testing.T) {
	if min := legacyExposureByIssuerDeprecatedAt.AddDate(0, 6, 0); legacyExposureByIssuerSunset.Before(min) {
		t.Fatalf("sunset %s is less than 6 months after deprecation %s", legacyExposureByIssuerSunset, legacyExposureByIssuerDeprecatedAt)
	}
}

func TestExposureByIssuerRoutes_LegacyDeprecatedSuccessorNot(t *testing.T) {
	h := readonlyTestHandler(t, func(c *config.Config) { c.RateLimitRPS = 100 })
	h.getPoolExposureByIssuerFn = func(context.Context) ([]*db.PoolExposureByIssuer, error) { return nil, nil }
	router, stop := NewRouter(h)
	t.Cleanup(stop)

	legacy := httptest.NewRecorder()
	router.ServeHTTP(legacy, httptest.NewRequest(http.MethodGet, "/pool/exposure-by-issuer", nil))
	if legacy.Header().Get("Deprecation") == "" || legacy.Header().Get("Sunset") == "" {
		t.Fatalf("legacy route must send Deprecation and Sunset, got %v", legacy.Header())
	}
	if got, want := legacy.Header().Get("Link"), `</pool/exposure/by-issuer>; rel="successor-version"`; got != want {
		t.Errorf("Link = %q, want %q", got, want)
	}

	successor := httptest.NewRecorder()
	router.ServeHTTP(successor, httptest.NewRequest(http.MethodGet, "/pool/exposure/by-issuer", nil))
	if successor.Code == http.StatusNotFound || successor.Code == http.StatusMethodNotAllowed {
		t.Fatalf("successor route not registered: %d", successor.Code)
	}
	for _, name := range []string{"Deprecation", "Sunset", "Link"} {
		if v := successor.Header().Get(name); v != "" {
			t.Errorf("successor route must not send %s, got %q", name, v)
		}
	}
}
