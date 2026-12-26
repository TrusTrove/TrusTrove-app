package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
)

// seriesCount reports how many method/route/status series the route
// histogram currently holds.
func seriesCount(t *testing.T) int {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, f := range families {
		if f.GetName() == "trustrove_http_route_request_duration_seconds" {
			return len(f.GetMetric())
		}
	}
	return 0
}

// sampleCount returns the observation count of one series (0 if absent).
func sampleCount(t *testing.T, method, route, status string) uint64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, f := range families {
		if f.GetName() != "trustrove_http_route_request_duration_seconds" {
			continue
		}
		for _, m := range f.GetMetric() {
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			if len(labels) == 3 && labels["method"] == method && labels["route"] == route && labels["status"] == status {
				return m.GetHistogram().GetSampleCount()
			}
		}
	}
	return 0
}

func TestPrometheusMiddlewareLabelsByRouteTemplateMethodAndStatus(t *testing.T) {
	r := chi.NewRouter()
	r.Use(PrometheusMiddleware)
	r.Get("/invoices/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	r.Post("/webhooks", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })

	before := seriesCount(t)
	for _, id := range []string{"inv-1", "inv-2", "inv-3"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/invoices/"+id, nil))
		if rec.Code != http.StatusTeapot {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks", nil))

	// Three different invoice ids share ONE series; the webhook route adds one.
	if got := seriesCount(t) - before; got != 2 {
		t.Fatalf("new series = %d, want 2 (raw paths must not create series)", got)
	}
	if sampleCount(t, "GET", "/invoices/{id}", "418") != 3 || sampleCount(t, "POST", "/webhooks", "201") != 1 {
		t.Fatal("expected method/route/status series to exist")
	}
}

func TestPrometheusMiddlewareBoundsUnmatchedAndUnknownMethods(t *testing.T) {
	r := chi.NewRouter()
	r.Use(PrometheusMiddleware)
	r.Get("/ok", func(http.ResponseWriter, *http.Request) {})

	before := seriesCount(t)
	for _, p := range []string{"/nope/1", "/nope/2", "/other/xyz"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, p, nil))
	}
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("BREW", "/nope/3", nil))

	// GET /unmatched 404 and OTHER /unmatched 404: two series for four requests.
	if got := seriesCount(t) - before; got != 2 {
		t.Fatalf("new series = %d, want 2", got)
	}
	if sampleCount(t, "OTHER", "unmatched", "405") != 1 || sampleCount(t, "GET", "unmatched", "404") != 3 {
		t.Fatal("unknown method must be reported as OTHER")
	}
}

func TestMethodLabel(t *testing.T) {
	if methodLabel("GET") != "GET" || methodLabel("get") != "OTHER" || methodLabel("") != "OTHER" {
		t.Fatal("methodLabel does not bound its output")
	}
}
