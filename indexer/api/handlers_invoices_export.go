package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"trusttrove/indexer/db"
)

var exportInvoicesForIssuerFn = func(ctx context.Context, issuer, status, asset string) ([]*db.DbInvoice, error) {
	return db.GetInvoicesForIssuerExport(ctx, issuer, status, asset)
}

func (h *APIHandler) HandleExportInvoices(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	status := r.URL.Query().Get("status")
	asset := r.URL.Query().Get("asset")
	if asset != "" && !isValidAssetContractID(asset) {
		http.Error(w, "invalid asset parameter: must be a Stellar asset contract ID (C...)", http.StatusBadRequest)
		return
	}
	// Reject explicit issuer filter to avoid confusion; export is always scoped to caller.
	if issuer := r.URL.Query().Get("issuer"); issuer != "" && issuer != userAddr {
		http.Error(w, "forbidden: export is limited to the authenticated issuer", http.StatusForbidden)
		return
	}

	fn := h.exportInvoicesForIssuerFn
	if fn == nil {
		fn = exportInvoicesForIssuerFn
	}
	invoices, err := fn(r.Context(), userAddr, status, asset)
	if err != nil {
		internalError(w, r, "failed to export invoices", err)
		return
	}

	filename := "invoices-" + time.Now().UTC().Format("20060102") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	cw := csv.NewWriter(w)
	header := []string{"id", "issuer", "buyer", "status", "face_value", "funded_amount", "discount_bps", "due_date", "created_at", "funded_at", "shipped_at", "buyer_confirmed_at", "repaid_at"}
	if err := cw.Write(header); err != nil {
		return
	}
	for _, inv := range invoices {
		row := []string{
			csvSafe(inv.ID),
			csvSafe(inv.Issuer),
			csvSafe(inv.Buyer),
			csvSafe(inv.Status),
			csvSafe(inv.FaceValue),
			csvSafe(inv.FundedAmount),
			strconv.Itoa(inv.DiscountBps),
			strconv.FormatInt(inv.DueDate, 10),
			strconv.FormatInt(inv.CreatedAt, 10),
			formatInt64Ptr(inv.FundedAt),
			formatInt64Ptr(inv.ShippedAt),
			formatInt64Ptr(inv.BuyerConfirmedAt),
			formatInt64Ptr(inv.RepaidAt),
		}
		if err := cw.Write(row); err != nil {
			return
		}
	}
	cw.Flush()
}

func formatInt64Ptr(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

// csvSafe neutralizes spreadsheet formula injection by prefixing a single quote
// when a value begins with a formula-leading character.
func csvSafe(s string) string {
	if s == "" {
		return s
	}
	first := s[0]
	if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' {
		return "'" + s
	}
	// Also guard values starting with whitespace followed by formula chars.
	trimmed := strings.TrimLeft(s, " \t\r")
	if trimmed != s && trimmed != "" {
		f := trimmed[0]
		if f == '=' || f == '+' || f == '-' || f == '@' {
			return "'" + s
		}
	}
	return s
}
