package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "http_request_duration_seconds",
		Help: "Duration of HTTP requests.",
	}, []string{"path"})

	// routeDuration is the per-route histogram (#1256). Every label is
	// bounded: method is limited to the standard verbs, route is the chi route
	// template (never the raw path) and status is the response code the handler
	// actually wrote.
	routeDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "trustrove",
		Name:      "http_route_request_duration_seconds",
		Help:      "Duration of HTTP requests by method, normalized route template and status code.",
		Buckets:   prometheus.DefBuckets,
	}, []string{"method", "route", "status"})
)

// PrometheusMiddleware records the duration of every request. It must run as
// global middleware (before routing) and read the matched chi route pattern
// after the inner handler returns: using r.URL.Path instead would create one
// time series per invoice id/address and unbounded cardinality.
func PrometheusMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		elapsed := time.Since(start).Seconds()
		route := routePattern(r)
		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		httpDuration.WithLabelValues(route).Observe(elapsed)
		routeDuration.WithLabelValues(methodLabel(r.Method), route, strconv.Itoa(status)).Observe(elapsed)
	})
}

// methodLabel bounds the method label: a client can send any token as the
// request method, so anything outside the standard verbs is reported as OTHER.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

// routePattern returns the bounded chi route template for the request, or
// "unmatched" when no route was selected (404s and requests handled before
// routing), so the label value is never client-controlled.
func routePattern(r *http.Request) string {
	if rctx := chi.RouteContext(r.Context()); rctx != nil {
		if pattern := rctx.RoutePattern(); pattern != "" {
			return pattern
		}
	}
	return "unmatched"
}
