package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const sessionTestAddress = "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"

func signSessionToken(t *testing.T, method jwt.SigningMethod, secret string, claims jwt.MapClaims) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(method, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return tok
}

func getAuthSession(t *testing.T, h *APIHandler, authHeader string) *httptest.ResponseRecorder {
	t.Helper()
	// The handler is exercised behind the same AuthMiddleware the router uses,
	// without the per-IP rate limiter shared by router-level tests.
	r := AuthMiddleware(h.cfg.JWTSecret)(http.HandlerFunc(h.HandleGetAuthSession))
	req := httptest.NewRequest(http.MethodGet, "/auth/session", nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAuthSession_ReturnsSubjectIssuedAtExpiryAndNetwork(t *testing.T) {
	h := newTestHandler(t)
	iat := time.Now().Add(-time.Minute).Unix()
	exp := time.Now().Add(time.Hour).Unix()
	tok := signSessionToken(t, jwt.SigningMethodHS256, h.cfg.JWTSecret, jwt.MapClaims{
		"sub": sessionTestAddress, "iat": iat, "exp": exp,
	})

	w := getAuthSession(t, h, "Bearer "+tok)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var got struct {
		Subject  string `json:"subject"`
		IssuedAt int64  `json:"issued_at"`
		Expiry   int64  `json:"expiry"`
		Network  string `json:"network"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if got.Subject != sessionTestAddress || got.IssuedAt != iat || got.Expiry != exp || got.Network != testNetworkPassphrase {
		t.Errorf("session = %+v, want subject=%s iat=%d exp=%d network=%s", got, sessionTestAddress, iat, exp, testNetworkPassphrase)
	}
	if strings.Contains(w.Body.String(), tok) {
		t.Error("response must not echo the bearer token")
	}
}

func TestAuthSession_RejectsMissingExpiredAndInvalidTokens(t *testing.T) {
	h := newTestHandler(t)
	now := time.Now()
	valid := jwt.MapClaims{"sub": sessionTestAddress, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}

	tests := []struct {
		name   string
		header string
	}{
		{"no header", ""},
		{"not a bearer scheme", "Basic abc"},
		{"garbage token", "Bearer not.a.jwt"},
		{"expired token", "Bearer " + signSessionToken(t, jwt.SigningMethodHS256, h.cfg.JWTSecret, jwt.MapClaims{
			"sub": sessionTestAddress, "iat": now.Add(-2 * time.Hour).Unix(), "exp": now.Add(-time.Hour).Unix(),
		})},
		{"wrong secret", "Bearer " + signSessionToken(t, jwt.SigningMethodHS256, "another-secret", valid)},
		{"missing subject", "Bearer " + signSessionToken(t, jwt.SigningMethodHS256, h.cfg.JWTSecret, jwt.MapClaims{
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if w := getAuthSession(t, h, tt.header); w.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401: %s", w.Code, w.Body.String())
			}
		})
	}
}
