package api

import (
	"errors"
	"log/slog"
	"net/http"

	"trusttrove/indexer/auth"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/stellar/go-stellar-sdk/keypair"
)

// GET /auth
func (h *APIHandler) HandleGetAuth(w http.ResponseWriter, r *http.Request) {
	address := r.URL.Query().Get("address")
	if address == "" {
		writeErrorResponse(w, r, http.StatusBadRequest, "BAD_REQUEST", "missing address parameter", []FieldError{{Field: "address", Message: "required"}})
		return
	}

	_, err := keypair.Parse(address)
	if err != nil {
		writeErrorResponse(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid address format", []FieldError{{Field: "address", Message: "invalid Stellar address"}})
		return
	}

	xdrString, err := auth.GenerateChallengeWithStore(r.Context(), h.authNonceStore(), h.serverKP, address, h.cfg.NetworkPassphrase)
	if err != nil {
		// The raw error can disclose signing internals; log it and return a
		// generic message (issue #921).
		internalError(w, r, "failed to generate challenge", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"transaction":        xdrString,
		"network_passphrase": h.cfg.NetworkPassphrase,
	})
}

// POST /auth
func (h *APIHandler) HandlePostAuth(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Transaction string `json:"transaction"`
	}
	if !decodeJSONBody(w, r, &body, maxAuthBodyBytes) {
		return
	}

	if body.Transaction == "" {
		writeErrorResponse(w, r, http.StatusBadRequest, "BAD_REQUEST", "missing transaction parameter", []FieldError{{Field: "transaction", Message: "required"}})
		return
	}

	clientAddr, err := auth.VerifyChallengeWithStore(r.Context(), h.authNonceStore(), body.Transaction, h.serverKP, h.cfg.NetworkPassphrase)
	if err != nil {
		// Keep the detailed error server-side and return only a stable
		// client message so XDR/library internals never leak (#1433).
		slog.WarnContext(r.Context(), "challenge verification failed",
			"error", err,
			"request_id", middleware.GetReqID(r.Context()),
		)
		writeErrorResponse(w, r, http.StatusUnauthorized, "UNAUTHORIZED", verificationErrorMessage(err), nil)
		return
	}

	token, err := auth.GenerateJWT(clientAddr, h.cfg.JWTSecret, h.cfg.JWTExpiryHours)
	if err != nil {
		internalError(w, r, "failed to generate authentication token", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"token": token,
	})
}

// GET /auth/session
//
// Introspects the caller's bearer token so clients can show the signed-in
// address and expiry without decoding untrusted claims themselves. The route
// sits behind AuthMiddleware, which already rejects missing, malformed,
// tampered and expired tokens with 401, so this handler only reports the claims
// the middleware validated. The token itself is never echoed back.
func (h *APIHandler) HandleGetAuthSession(w http.ResponseWriter, r *http.Request) {
	session, ok := GetTokenSession(r.Context())
	if !ok {
		writeErrorResponse(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "missing token session", nil)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"subject":   session.Subject,
		"issued_at": session.IssuedAt,
		"expiry":    session.Expiry,
		"network":   h.cfg.NetworkPassphrase,
	})
}

// verificationErrorMessage maps a VerifyChallenge error to one of a small set
// of stable client messages. Unknown errors fall back to a generic message.
func verificationErrorMessage(err error) string {
	switch {
	case errors.Is(err, auth.ErrMalformedChallenge):
		return "malformed challenge transaction"
	case errors.Is(err, auth.ErrExpiredChallenge):
		return "challenge has expired"
	case errors.Is(err, auth.ErrBadSignature):
		return "invalid challenge signature"
	case errors.Is(err, auth.ErrNonceReplayed):
		return "challenge has already been used"
	default:
		return "challenge verification failed"
	}
}

// authNonceStore returns the handler's configured nonce store.
func (h *APIHandler) authNonceStore() auth.NonceStore {
	if h.nonceStore != nil {
		return h.nonceStore
	}
	return auth.DefaultNonceStore()
}
