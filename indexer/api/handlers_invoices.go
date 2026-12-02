package api

import (
	"net/http"
	"strconv"

	"trusttrove/indexer/db"

	"github.com/go-chi/chi/v5"
	"github.com/stellar/go-stellar-sdk/strkey"
)

// GET /invoices/{id}
func (h *APIHandler) HandleGetInvoiceByID(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		http.Error(w, "missing invoice id", http.StatusBadRequest)
		return
	}

	invoice, err := h.getInvoiceByIDFn(r.Context(), id)
	if err != nil {
		// The raw DB error can disclose table/column names; log it and return
		// a generic message (issue #921).
		internalError(w, r, "failed to retrieve invoice", err)
		return
	}

	if invoice == nil {
		http.Error(w, "invoice not found", http.StatusNotFound)
		return
	}

	writeJSON(w, http.StatusOK, invoice)
}

// PATCH /invoices/{id}/status updates an invoice's lifecycle status. Used by
// the web app's creation cleanup path to mark a newly created invoice as
// Cancelled when its immediate on-chain listing cannot be completed, so the
// invoice is not left "pending listing" forever (issue #1097).
func (h *APIHandler) HandlePatchInvoiceStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		http.Error(w, "missing invoice id", http.StatusBadRequest)
		return
	}

	var req struct {
		Status string `json:"status"`
	}
	if !decodeJSONBody(w, r, &req, maxPatchInvoiceStatusBodyBytes) {
		return
	}
	if req.Status == "" {
		http.Error(w, "status is required", http.StatusBadRequest)
		return
	}

	if err := h.patchInvoiceStatusFn(r.Context(), id, req.Status); err != nil {
		internalError(w, r, "failed to update invoice status", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": req.Status})
}

// GET /invoices
func (h *APIHandler) HandleGetInvoices(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	issuer := r.URL.Query().Get("issuer")
	asset := r.URL.Query().Get("asset")

	if asset != "" && !isValidAssetContractID(asset) {
		http.Error(w, "invalid asset parameter: must be a Stellar asset contract ID (C...)", http.StatusBadRequest)
		return
	}

	// Parse pagination params
	page := 1
	limit := 20

	if pageStr := r.URL.Query().Get("page"); pageStr != "" {
		if v, err := strconv.Atoi(pageStr); err == nil && v >= 1 {
			page = v
		} else {
			http.Error(w, "invalid page parameter: must be a positive integer", http.StatusBadRequest)
			return
		}
	}

	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if v, err := strconv.Atoi(limitStr); err == nil && v >= 1 {
			if v > 100 {
				limit = 100
			} else {
				limit = v
			}
		} else {
			http.Error(w, "invalid limit parameter: must be a positive integer", http.StatusBadRequest)
			return
		}
	}

	offset := (page - 1) * limit

	invoices, total, err := db.GetInvoicesPageFiltered(r.Context(), status, issuer, asset, limit, offset)
	if err != nil {
		// The raw DB error can disclose table/column names; log it and return
		// a generic message (issue #921).
		internalError(w, r, "failed to retrieve invoices", err)
		return
	}

	// Ensure data is always a JSON array, never null
	if invoices == nil {
		invoices = []*db.DbInvoice{}
	}

	totalPages := (total + limit - 1) / limit
	if totalPages < 1 {
		totalPages = 1
	}

	resp := map[string]interface{}{
		"data":       invoices,
		"total":      total,
		"page":       page,
		"limit":      limit,
		"totalPages": totalPages,
	}

	writeJSON(w, http.StatusOK, resp)
}

// isValidAssetContractID reports whether s is a well-formed Soroban contract
// strkey (56 characters, "C" prefix, valid checksum), which is how funding
// assets (SAC token contracts) are identified.
func isValidAssetContractID(s string) bool {
	_, err := strkey.Decode(strkey.VersionByteContract, s)
	return err == nil
}
