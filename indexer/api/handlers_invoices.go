package api

import (
	"net/http"
	"strconv"
	"strings"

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

// validInvoiceStatuses matches the invoices_status_check constraint from
// migration 012. Status comparison in Postgres is case-sensitive, so only
// these exact values are accepted by list and export filters.
var validInvoiceStatuses = []string{"Created", "Listed", "Funded", "Active", "Confirmed", "Repaid", "Defaulted"}

func isValidInvoiceStatus(status string) bool {
	for _, s := range validInvoiceStatuses {
		if status == s {
			return true
		}
	}
	return false
}

func invalidStatusError(w http.ResponseWriter) {
	http.Error(w, "invalid status parameter: must be one of "+strings.Join(validInvoiceStatuses, ", "), http.StatusBadRequest)
}

// GET /invoices
func (h *APIHandler) HandleGetInvoices(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	issuer := r.URL.Query().Get("issuer")
	asset := r.URL.Query().Get("asset")

	if status != "" && !isValidInvoiceStatus(status) {
		invalidStatusError(w)
		return
	}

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

	// Cursor (keyset) pagination: opt in with ?cursor= (empty for the first
	// page) and follow next_cursor. It is stable under inserts and never
	// repeats rows that share a created_at, unlike page/offset (issue #1231).
	if r.URL.Query().Has("cursor") {
		if r.URL.Query().Has("page") {
			http.Error(w, "invalid pagination: use either cursor or page, not both", http.StatusBadRequest)
			return
		}
		h.getInvoicesByCursor(w, r, status, issuer, asset, r.URL.Query().Get("cursor"), limit)
		return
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

	h.setWatermarkHeaders(w, r)
	writeJSON(w, http.StatusOK, resp)
}

// isValidAssetContractID reports whether s is a well-formed Soroban contract
// strkey (56 characters, "C" prefix, valid checksum), which is how funding
// assets (SAC token contracts) are identified.
func isValidAssetContractID(s string) bool {
	_, err := strkey.Decode(strkey.VersionByteContract, s)
	return err == nil
}

// GET /invoices/{id}/events
func (h *APIHandler) HandleGetInvoiceEvents(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		http.Error(w, "missing invoice id", http.StatusBadRequest)
		return
	}

	invoice, err := h.getInvoiceByIDFn(r.Context(), id)
	if err != nil {
		internalError(w, r, "failed to retrieve invoice", err)
		return
	}
	if invoice == nil {
		http.Error(w, "invoice not found", http.StatusNotFound)
		return
	}

	events, err := h.getInvoiceEventsFn(r.Context(), id)
	if err != nil {
		internalError(w, r, "failed to retrieve invoice events", err)
		return
	}
	if events == nil {
		events = []*db.EventLog{}
	}

	h.setWatermarkHeaders(w, r)
	writeJSON(w, http.StatusOK, events)
}

func (h *APIHandler) getInvoicesByCursor(w http.ResponseWriter, r *http.Request, status, issuer, asset, cursor string, limit int) {
	var after *db.InvoiceCursor
	if cursor != "" {
		c, err := db.DecodeInvoiceCursor(cursor)
		if err != nil {
			http.Error(w, "invalid cursor parameter: use a next_cursor value returned by this endpoint", http.StatusBadRequest)
			return
		}
		after = &c
	}

	invoices, nextCursor, err := db.GetInvoicesCursor(r.Context(), status, issuer, asset, 0, 0, after, limit)
	if err != nil {
		internalError(w, r, "failed to retrieve invoices", err)
		return
	}

	var next *string
	if nextCursor != "" {
		next = &nextCursor
	}
	h.setWatermarkHeaders(w, r)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data":        invoices,
		"limit":       limit,
		"next_cursor": next,
	})
}
