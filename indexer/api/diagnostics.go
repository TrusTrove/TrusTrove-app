package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"trusttrove/indexer/db"

	"github.com/golang-jwt/jwt/v5"
)

type ComponentStatus string

const (
	StatusHealthy   ComponentStatus = "HEALTHY"
	StatusDegraded  ComponentStatus = "DEGRADED"
	StatusUnhealthy ComponentStatus = "UNHEALTHY"
)

type DiagnosticsResponse struct {
	Database     ComponentStatus `json:"database"`
	RPC          ComponentStatus `json:"rpc"`
	Listener     ComponentStatus `json:"listener"`
	LastLedger   uint64          `json:"last_ledger"`
	QueueAge     int64           `json:"queue_age_seconds"`
}

func (h *APIHandler) HandleDiagnostics(w http.ResponseWriter, r *http.Request) {
	authHeader := r.Header.Get("Authorization")
	isOperator := false

	if authHeader != "" {
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			tokenStr := strings.TrimSpace(parts[1])
			token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
				return []byte(h.cfg.JWTSecret), nil
			})
			if err == nil && token != nil && token.Valid {
				if claims, ok := token.Claims.(jwt.MapClaims); ok {
					if role, _ := claims["role"].(string); role == "operator" {
						isOperator = true
					}
				}
			}
		}
	}

	if !isOperator {
		operatorKey := r.Header.Get("X-Operator-Key")
		if h.cfg.OperatorKey == "" || operatorKey != h.cfg.OperatorKey {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: operator access required"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var dbStatus ComponentStatus = StatusHealthy
	var lastLedger uint64
	var queueAge int64

	if db.Pool != nil {
		if err := db.Pool.Ping(ctx); err != nil {
			dbStatus = StatusUnhealthy
		}
		if ledger, err := db.GetLastProcessedLedger(ctx, db.Pool); err == nil {
			lastLedger = ledger
		}
		if age, err := db.GetQueueAgeSeconds(ctx, db.Pool); err == nil {
			queueAge = age
		}
	} else {
		dbStatus = StatusUnhealthy
	}

	rpcStatus := StatusHealthy
	listenerStatus := StatusHealthy

	resp := DiagnosticsResponse{
		Database:   dbStatus,
		RPC:        rpcStatus,
		Listener:   listenerStatus,
		LastLedger: lastLedger,
		QueueAge:   queueAge,
	}

	writeJSON(w, http.StatusOK, resp)
}
