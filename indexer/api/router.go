package api

import (
	"container/list"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	indexermiddleware "trusttrove/indexer/middleware"

	"github.com/getsentry/sentry-go"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/golang-jwt/jwt/v5"
)

func AuthMiddleware(jwtSecret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				http.Error(w, "Unauthorized: missing token", http.StatusUnauthorized)
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				http.Error(w, "Unauthorized: invalid header format", http.StatusUnauthorized)
				return
			}

			tokenStr := strings.TrimSpace(parts[1])
			if tokenStr == "" || strings.ContainsAny(tokenStr, " \t\r\n") {
				http.Error(w, "Unauthorized: invalid header format", http.StatusUnauthorized)
				return
			}

			token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
				}
				return []byte(jwtSecret), nil
			}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithIssuedAt())

			if err != nil || !token.Valid {
				http.Error(w, "Unauthorized: invalid or expired token", http.StatusUnauthorized)
				return
			}

			claims, ok := token.Claims.(jwt.MapClaims)
			if !ok {
				http.Error(w, "Unauthorized: invalid claims", http.StatusUnauthorized)
				return
			}

			sub, ok := claims["sub"].(string)
			if !ok {
				http.Error(w, "Unauthorized: missing sub claim", http.StatusUnauthorized)
				return
			}

			session := TokenSession{Subject: sub}
			if iat, ok := claims["iat"].(float64); ok {
				session.IssuedAt = int64(iat)
			}
			if exp, ok := claims["exp"].(float64); ok {
				session.Expiry = int64(exp)
			}

			ctx := WithTokenSession(WithUserAddress(r.Context(), sub), session)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

const defaultCORSMaxAgeSeconds = 600

// corsExposedHeaders lets browser clients read the request id, watermark and
// rate-limit headers cross-origin (#1435).
const corsExposedHeaders = "X-Request-Id, X-Indexer-Ledger, X-Indexer-Ledger-Closed-At, Retry-After"

func CORSMiddleware(allowedOrigins []string, maxAgeSeconds ...int) func(http.Handler) http.Handler {
	originSet := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		origin := strings.TrimSpace(o)
		if origin != "" {
			originSet[origin] = struct{}{}
		}
	}

	maxAge := defaultCORSMaxAgeSeconds
	if len(maxAgeSeconds) > 0 && maxAgeSeconds[0] >= 0 {
		maxAge = maxAgeSeconds[0]
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" {
				if _, ok := originSet[origin]; ok {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Vary", "Origin")
					w.Header().Set("Access-Control-Expose-Headers", corsExposedHeaders)
				} else {
					w.WriteHeader(http.StatusForbidden)
					return
				}
			}

			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

			if r.Method == http.MethodOptions {
				w.Header().Set("Access-Control-Max-Age", strconv.Itoa(maxAge))
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RecoveryMiddleware recovers panics in downstream handlers, reports them to
// Sentry (a no-op if SENTRY_DSN is unset), logs the panic and stack trace
// through the app's structured slog logger, and returns a 500 to the client
// instead of letting chi's default Recoverer print an unstructured stack
// trace straight to stdout.
func RecoveryMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rvr := recover(); rvr != nil {
					sentry.CurrentHub().Recover(rvr)

					slog.Error("panic recovered in HTTP handler",
						"error", fmt.Sprintf("%v", rvr),
						"stack", string(debug.Stack()),
						"method", r.Method,
						"path", r.URL.Path,
						"request_id", middleware.GetReqID(r.Context()),
					)

					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("X-Request-Id", middleware.GetReqID(r.Context()))
					w.WriteHeader(http.StatusInternalServerError)
					body, _ := json.Marshal(map[string]string{"error": "internal server error", "request_id": middleware.GetReqID(r.Context())})
					_, _ = w.Write(body)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func SecurityHeadersMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'")
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			next.ServeHTTP(w, r)
		})
	}
}

type clientBucket struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
}

type perClientRateLimiter struct {
	mu       sync.RWMutex
	buckets  map[string]*clientBucket
	lru      *list.List
	lruIndex map[string]*list.Element
	rps      float64
	burst    int
	maxSize  int
	done     chan struct{}
}

func newPerClientRateLimiter(rps int, burst int, maxSize int) *perClientRateLimiter {
	rl := &perClientRateLimiter{
		buckets:  make(map[string]*clientBucket),
		lru:      list.New(),
		lruIndex: make(map[string]*list.Element),
		rps:      float64(rps),
		burst:    burst,
		maxSize:  maxSize,
		done:     make(chan struct{}),
	}
	go rl.cleanupLoop()
	return rl
}

func (rl *perClientRateLimiter) Stop() {
	close(rl.done)
}

func (rl *perClientRateLimiter) allow(clientKey string) bool {
	rl.mu.Lock()
	bucket, ok := rl.buckets[clientKey]
	if !ok {
		bucket = &clientBucket{
			tokens: float64(rl.burst),
			last:   time.Now(),
		}
		rl.buckets[clientKey] = bucket
		rl.lruIndex[clientKey] = rl.lru.PushFront(clientKey)
		if len(rl.buckets) > rl.maxSize {
			rl.evictOldest()
		}
	} else if elem, tracked := rl.lruIndex[clientKey]; tracked {
		rl.lru.MoveToFront(elem)
	}
	rl.mu.Unlock()

	bucket.mu.Lock()
	defer bucket.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(bucket.last).Seconds()
	bucket.tokens += elapsed * rl.rps
	if bucket.tokens > float64(rl.burst) {
		bucket.tokens = float64(rl.burst)
	}
	bucket.last = now

	if bucket.tokens >= 1 {
		bucket.tokens--
		return true
	}
	return false
}

// evictOldest drops the least-recently-used client bucket in O(1). The caller
// holds rl.mu; the LRU list is only touched under that lock, so there is no
// per-bucket lock to take and no race with allow()'s refill updates.
func (rl *perClientRateLimiter) evictOldest() {
	back := rl.lru.Back()
	if back == nil {
		return
	}
	key, _ := back.Value.(string)
	rl.lru.Remove(back)
	delete(rl.lruIndex, key)
	delete(rl.buckets, key)
}

func (rl *perClientRateLimiter) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			rl.evictStale()
		case <-rl.done:
			return
		}
	}
}

func (rl *perClientRateLimiter) evictStale() {
	cutoff := time.Now().Add(-10 * time.Minute)
	rl.mu.Lock()
	defer rl.mu.Unlock()
	for key, bucket := range rl.buckets {
		bucket.mu.Lock()
		stale := bucket.last.Before(cutoff)
		bucket.mu.Unlock()
		if stale {
			delete(rl.buckets, key)
			if elem, ok := rl.lruIndex[key]; ok {
				rl.lru.Remove(elem)
				delete(rl.lruIndex, key)
			}
		}
	}
}

func getClientKey(r *http.Request) string {
	if sub, ok := GetUserAddress(r.Context()); ok {
		return "jwt:" + sub
	}

	addr := r.RemoteAddr
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	return "ip:" + addr
}

func parseTrustedProxyCIDRs(raw string) []*net.IPNet {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	cidrs := make([]*net.IPNet, 0)
	for _, entry := range strings.Split(raw, ",") {
		cidr := strings.TrimSpace(entry)
		if cidr == "" {
			continue
		}
		if ip := net.ParseIP(cidr); ip != nil {
			if ip.To4() != nil {
				cidr = ip.String() + "/32"
			} else {
				cidr = ip.String() + "/128"
			}
		}
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			slog.Warn("invalid trusted proxy CIDR; ignoring", "cidr", cidr, "error", err)
			continue
		}
		cidrs = append(cidrs, network)
	}
	return cidrs
}

func ipInNetworks(ip net.IP, networks []*net.IPNet) bool {
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// trustedClientIP resolves the client address behind a trusted proxy. The
// proxy appends the peer it saw to the right of X-Forwarded-For, so only the
// rightmost hop can be trusted: anything to its left is client-supplied and
// may be spoofed. Walking right-to-left and skipping known proxy addresses
// picks the first hop the chain does not vouch for (#1083), unlike the old
// leftmost-wins behavior that let a client mint a new rate-limit key per
// request.
func trustedClientIP(r *http.Request, trustedProxyNets []*net.IPNet) string {
	if len(trustedProxyNets) == 0 {
		return ""
	}

	remoteHost := r.RemoteAddr
	if host, _, err := net.SplitHostPort(remoteHost); err == nil {
		remoteHost = host
	}
	remoteIP := net.ParseIP(remoteHost)
	if remoteIP == nil {
		return ""
	}

	// Forwarded headers are only meaningful when the immediate peer is a
	// proxy we configured; otherwise they came straight from the client.
	if !ipInNetworks(remoteIP, trustedProxyNets) {
		return ""
	}

	if value := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); value != "" {
		parts := strings.Split(value, ",")
		var leftmost net.IP
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if candidate == "" {
				continue
			}
			ip := net.ParseIP(candidate)
			if ip == nil {
				continue
			}
			if leftmost == nil {
				leftmost = ip
			}
			if !ipInNetworks(ip, trustedProxyNets) {
				return ip.String()
			}
		}
		// Every hop is a trusted proxy: the leftmost one is the originator.
		if leftmost != nil {
			return leftmost.String()
		}
		return ""
	}

	// Fall back to single-value proxy headers only when X-Forwarded-For is
	// absent. They have no hop list to walk, but the peer check above still
	// guarantees they were set by a trusted proxy.
	for _, headerName := range []string{"X-Real-IP", "True-Client-IP"} {
		if value := strings.TrimSpace(r.Header.Get(headerName)); value != "" {
			if ip := net.ParseIP(value); ip != nil {
				return ip.String()
			}
		}
	}
	return ""
}

func TrustedProxyMiddleware(trustedProxyCIDRs []string) func(http.Handler) http.Handler {
	trustedProxyNets := parseTrustedProxyCIDRs(strings.Join(trustedProxyCIDRs, ","))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if trustedIP := trustedClientIP(r, trustedProxyNets); trustedIP != "" {
				r.RemoteAddr = net.JoinHostPort(trustedIP, "0")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func RateLimitMiddleware(rl *perClientRateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clientKey := getClientKey(r)
			if !rl.allow(clientKey) {
				w.Header().Set("Retry-After", "1")
				http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func NewRouter(h *APIHandler) (*chi.Mux, func()) {
	r := chi.NewRouter()

	// Global middleware
	r.Use(middleware.RequestID)
	r.Use(AccessLogMiddleware())
	r.Use(ErrorRequestIDMiddleware())
	r.Use(indexermiddleware.PrometheusMiddleware)
	r.Use(RecoveryMiddleware())
	r.Use(TrustedProxyMiddleware(h.cfg.TrustedProxyCIDRs))
	corsMaxAge := h.cfg.CORSMaxAge
	if corsMaxAge <= 0 {
		corsMaxAge = defaultCORSMaxAgeSeconds
	}
	r.Use(CORSMiddleware(h.cfg.CORSAllowedOrigins, corsMaxAge))
	r.Use(SecurityHeadersMiddleware())

	// Per-client rate limiter for auth and invoice creation
	// Max 1000 clients to bound memory usage
	rl := newPerClientRateLimiter(h.cfg.RateLimitRPS, h.cfg.RateLimitRPS*2, 1000)
	invoiceLimiter := indexermiddleware.NewInvoiceRateLimiterWithConfig(h.cfg.InvoiceRateLimit, h.cfg.InvoiceRateLimitWindow)

	// Prometheus metrics are public for local development, but deployments can
	// require a bearer token without changing the scrape URL.
	metrics := MetricsHandler().ServeHTTP
	if h.cfg.MetricsToken == "" {
		slog.Warn("metrics endpoint is unauthenticated; set METRICS_TOKEN in production")
		r.Get("/metrics", metrics)
	} else {
		r.With(metricsTokenMiddleware(h.cfg.MetricsToken)).Get("/metrics", metrics)
	}

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := h.CheckHealth(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status": "degraded", "error": "listener or database unavailable"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status": "ok"}`))
	})

	// Readiness (503 while the indexer is sustainedly behind the chain). Kept
	// separate from /health so liveness never depends on lag (issue #1261).
	r.Get("/ready", h.HandleReady)

	// Operator-only component diagnostics (bearer OPERATOR_TOKEN, issue #1260).
	r.With(RateLimitMiddleware(rl)).Get("/diagnostics", h.HandleDiagnostics)

	// Unprotected authentication routes (rate limited)
	r.Group(func(r chi.Router) {
		r.Use(RateLimitMiddleware(rl))
		r.Get("/auth", h.HandleGetAuth)
		r.Post("/auth", h.HandlePostAuth)
	})

	// Public read-only routes (rate limited to protect the API and Soroban-backed reads)
	r.Group(func(r chi.Router) {
		r.Use(RateLimitMiddleware(rl))
		r.Get("/stats", h.HandleGetStats)
		r.Get("/events", h.HandleGetEvents)
		r.Get("/webhooks/event-types", h.HandleGetWebhookEventTypePreview)
		r.Get("/transactions/{hash}", h.HandleGetEventsByTxHash)
		r.Get("/invoices/by-document-hash/{hash}", h.HandleGetInvoicesByDocumentHash)
		r.Get("/invoices/{id}/events", h.HandleGetInvoiceEvents)
		r.Get("/invoices/{id}", h.HandleGetInvoiceByID)
		r.Get("/invoices", h.HandleGetInvoices)
		r.Get("/invoices/aging", h.HandleGetIssuerReceivablesAging)
		r.Get("/parties/{address}/history", h.HandleGetPartyHistory)
		r.Get("/pool/stats", h.HandleGetPoolStats)
		r.Get(exposureByIssuerSuccessor, h.HandleGetPoolExposureByIssuer)
		r.With(DeprecatedRoute(legacyExposureByIssuerDeprecatedAt, legacyExposureByIssuerSunset, exposureByIssuerSuccessor)).
			Get("/pool/exposure-by-issuer", h.HandleGetPoolExposureByIssuer)
		r.Get("/ledger-gaps", h.HandleGetLedgerGaps)
		r.Get("/pool/snapshots", h.HandleGetPoolSnapshots)
		r.Get("/pool/position/{address}", h.HandleGetLPPosition)
		r.Get("/pool/exposure/by-buyer", h.HandleGetPoolExposureByBuyer)
		r.Get("/pool/maturity-ladder", h.HandleGetPoolMaturityLadder)
		r.Get("/lp/{address}/cash-flow", h.HandleGetLPCashFlow)
	})

	// Protected routes (rate limited)
	r.Group(func(r chi.Router) {
		r.Use(AuthMiddleware(h.cfg.JWTSecret))
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if addr, ok := GetUserAddress(req.Context()); ok {
					req = req.WithContext(indexermiddleware.WithClientAddress(req.Context(), addr))
				}
				next.ServeHTTP(w, req)
			})
		})
		r.Use(RateLimitMiddleware(rl))
		r.With(indexermiddleware.InvoiceRateLimitMiddleware(invoiceLimiter)).Post("/invoices", h.HandleCreateInvoice)
		r.Post("/invoices/submit", h.HandleSubmitInvoice)
		r.Get("/invoices/export", h.HandleExportInvoices)
		r.Get("/auth/session", h.HandleGetAuthSession)
		r.Get("/backfill/jobs/{id}", h.HandleGetBackfillJob)
		r.Patch("/invoices/{id}/status", h.HandlePatchInvoiceStatus)

		// Webhooks
		r.Post("/webhooks", h.HandleCreateWebhook)
		r.Get("/webhooks", h.HandleGetWebhooks)
		r.Get("/webhooks/{id}/deliveries", h.HandleGetWebhookDeliveries)
		r.Get("/webhooks/{id}/audit", h.HandleGetWebhookAuditLogs)
		r.Post("/webhooks/{id}/test", h.HandleTestWebhook)
		r.Post("/webhooks/{id}/verify", h.HandleVerifyWebhook)
		r.Post("/webhooks/{id}/deliveries/{deliveryId}/retry", h.HandleRetryWebhookDelivery)
		r.Post("/webhooks/{id}/rotate-secret", h.HandleRotateWebhookSecret)
		r.Delete("/webhooks/{id}", h.HandleDeleteWebhook)
		r.Post("/webhooks/{id}/pause", h.HandlePauseWebhook)
		r.Post("/webhooks/{id}/resume", h.HandleResumeWebhook)
	})

	return r, func() {
		rl.Stop()
		invoiceLimiter.Stop()
	}
}

// AccessLogMiddleware returns a chi-compatible middleware that emits a single
// structured slog record per request. It deliberately logs only the request
// path (never the query string) and no request headers, so query parameters
// and Authorization tokens cannot leak into access logs.
func AccessLogMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			requestID := middleware.GetReqID(r.Context())
			w.Header().Set("X-Request-Id", requestID)

			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			slog.Info("http request",
				"request_id", requestID,
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", ww.BytesWritten(),
				"duration", time.Since(start),
			)
		})
	}
}

func metricsTokenMiddleware(expected string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+expected {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
