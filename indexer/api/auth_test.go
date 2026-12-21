package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"trusttrove/indexer/auth"

	"github.com/stellar/go-stellar-sdk/keypair"
)

func TestHandleGetAuthSession_ValidToken(t *testing.T) {
	h := newTestHandler(t)
	clientKP, _ := keypair.Random()

	token, err := auth.GenerateJWT(clientKP.Address(), h.cfg.JWTSecret, 1)
	if err != nil {
		t.Fatalf("generate jwt: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/session", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()

	h.HandleGetAuthSession(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body: %s", w.Code, http.StatusOK, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp);
		err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if resp["subject"] != clientKP.Address() {
		t.Errorf("subject: got %v, want %v", resp["subject"], clientKP.Address())
	}
	if resp["network"] != testNetworkPassphrase {
		t.Errorf("network: got %v, want %v", resp["network"], testNetworkPassphrase)
	}
	if resp["issued_at"] == nil || resp["expiry"] == nil {
		t.Error("missing issued_at or expiry in response")
	}
}

func TestHandleGetAuthSession_MissingToken(t *testing.T) {
	h := newTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/auth/session", nil)
	w := httptest.NewRecorder()

	h.HandleGetAuthSession(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("got status %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestHandleGetAuthSession_ExpiredToken(t *testing.T) {
	h := newTestHandler(t)
	clientKP, _ := keypair.Random()

	// Generate token with negative expiry (already expired)
	token, err := auth.GenerateJWT(clientKP.Address(), h.cfg.JWTSecret, -1)
	if err != nil {
		t.Fatalf("generate jwt: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/session", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()

	h.HandleGetAuthSession(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("got status %d for expired token, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestHandleGetAuthSession_InvalidToken(t *testing.T) {
	h := newTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/auth/session", nil)
	req.Header.Set("Authorization", "Bearer invalid.jwt.token")
	w := httptest.NewRecorder()

	h.HandleGetAuthSession(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("got status %d for invalid token, want %d", w.Code, http.StatusUnauthorized)
	}
}
