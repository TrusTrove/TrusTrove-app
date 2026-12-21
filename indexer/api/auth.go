package api

import (
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// GET /auth/session
func (h *APIHandler) HandleGetAuthSession(w http.ResponseWriter, r *http.Request) {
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
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(h.cfg.JWTSecret), nil
	})

	if err != nil || !token.Valid {
		http.Error(w, "Unauthorized: invalid or expired token", http.StatusUnauthorized)
		return
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		http.Error(w, "Unauthorized: invalid claims", http.StatusUnauthorized)
		return
	}

	sub, _ := claims["sub"].(string)
	issuedAt := int64(0)
	if iat, ok := claims["iat"].(float64); ok {
		issuedAt = int64(iat)
	}
	expiry := int64(0)
	if exp, ok := claims["exp"].(float64); ok {
		expiry = int64(exp)
	}

	network := h.cfg.NetworkPassphrase

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"subject":    sub,
		"issued_at":  issuedAt,
		"expiry":     expiry,
		"network":    network,
	})
}
