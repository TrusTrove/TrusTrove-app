package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stellar/go-stellar-sdk/strkey"
)

func (h *APIHandler) HandleGetInvoicesByDocumentHash(w http.ResponseWriter, r *http.Request) {
	documentHash := chi.URLParam(r, "hash")
	if !documentHashPattern.MatchString(documentHash) {
		http.Error(w, "invalid document hash: must be 64 lowercase hexadecimal characters without a 0x prefix", http.StatusBadRequest)
		return
	}

	// IDs are returned as bare 64-character hex by default so they can be
	// passed straight to /invoices/{id}. The legacy 0x-prefixed form remains
	// available through ?format=0x for existing callers.
	legacyPrefix := false
	if format := r.URL.Query().Get("format"); format != "" {
		if format != "0x" {
			http.Error(w, "invalid format parameter: supported value is 0x", http.StatusBadRequest)
			return
		}
		legacyPrefix = true
	}

	ids, err := h.getInvoiceIDsByDocumentHashFn(r.Context(), documentHash)
	if err != nil {
		internalError(w, r, "failed to get invoices by document hash", err)
		return
	}
	for i, id := range ids {
		bare := strings.TrimPrefix(id, "0x")
		if legacyPrefix {
			ids[i] = "0x" + bare
		} else {
			ids[i] = bare
		}
	}
	writeJSON(w, http.StatusOK, map[string][]string{"invoiceIds": ids})
}

func (h *APIHandler) HandleGetPartyHistory(w http.ResponseWriter, r *http.Request) {
	address := chi.URLParam(r, "address")
	decoded, err := strkey.Decode(strkey.VersionByteAccountID, address)
	if err != nil || len(decoded) != 32 {
		http.Error(w, "invalid Stellar account address", http.StatusBadRequest)
		return
	}

	history, err := h.getPartyHistoryFn(r.Context(), address, time.Now().Unix())
	if err != nil {
		internalError(w, r, "failed to get party history", err)
		return
	}
	writeJSON(w, http.StatusOK, history)
}
