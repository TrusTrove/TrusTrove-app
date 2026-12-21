package api

import (
	"net/http"
	"strconv"
	"time"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
	"github.com/stellar/go-stellar-sdk/keypair"
)

// GET /invoices/aging
func (h *APIHandler) HandleGetIssuerReceivablesAging(w http.ResponseWriter, r *http.Request) {
	issuer := r.URL.Query().Get("issuer")
	if issuer == "" {
		http.Error(w, "issuer query parameter is required", http.StatusBadRequest)
		return
	}
	if _, err := keypair.Parse(issuer); err != nil {
		http.Error(w, "invalid issuer parameter: must be a Stellar account address", http.StatusBadRequest)
		return
	}

	asOf := time.Now().UTC().Unix()
	if s := r.URL.Query().Get("as_of"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 {
			http.Error(w, "invalid as_of parameter: must be a unix timestamp (seconds)", http.StatusBadRequest)
			return
		}
		asOf = v
	}

	resp, err := h.getIssuerAgingFn(r.Context(), issuer, asOf)
	if err != nil {
		internalError(w, r, "failed to retrieve issuer receivables aging", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /pool/exposure/by-buyer
func (h *APIHandler) HandleGetPoolExposureByBuyer(w http.ResponseWriter, r *http.Request) {
	asOf := time.Now().UTC().Unix()
	if s := r.URL.Query().Get("as_of"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 {
			http.Error(w, "invalid as_of parameter: must be a unix timestamp (seconds)", http.StatusBadRequest)
			return
		}
		asOf = v
	}
	resp, err := h.getPoolExposureByBuyerFn(r.Context(), asOf)
	if err != nil {
		internalError(w, r, "failed to retrieve pool exposure by buyer", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /pool/maturity-ladder
func (h *APIHandler) HandleGetPoolMaturityLadder(w http.ResponseWriter, r *http.Request) {
	asOf := time.Now().UTC().Unix()
	if s := r.URL.Query().Get("as_of"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 {
			http.Error(w, "invalid as_of parameter: must be a unix timestamp (seconds)", http.StatusBadRequest)
			return
		}
		asOf = v
	}
	resp, err := h.getPoolMaturityLadderFn(r.Context(), asOf)
	if err != nil {
		internalError(w, r, "failed to retrieve pool maturity ladder", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /lp/{address}/cash-flow
func (h *APIHandler) HandleGetLPCashFlow(w http.ResponseWriter, r *http.Request) {
	address := chi.URLParam(r, "address")
	if address == "" {
		http.Error(w, "missing address parameter", http.StatusBadRequest)
		return
	}
	if _, err := keypair.Parse(address); err != nil {
		http.Error(w, "invalid address parameter: must be a Stellar account address", http.StatusBadRequest)
		return
	}

	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 100 {
			http.Error(w, "invalid limit parameter: must be an integer between 1 and 100", http.StatusBadRequest)
			return
		}
		limit = v
	}

	var after *db.LPCashFlowCursor
	if r.URL.Query().Has("cursor") {
		cur := r.URL.Query().Get("cursor")
		if cur != "" {
			c, err := db.DecodeLPCashFlowCursor(cur)
			if err != nil {
				http.Error(w, "invalid cursor parameter", http.StatusBadRequest)
				return
			}
			after = &c
		}
	}

	resp, err := h.getLPCashFlowFn(r.Context(), address, after, limit)
	if err != nil {
		internalError(w, r, "failed to retrieve LP cash-flow history", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
