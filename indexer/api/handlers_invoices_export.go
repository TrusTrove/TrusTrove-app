package api

import (
	"encoding/csv"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"trusttrove/indexer/db"
)

// exportPageSize is the number of invoices fetched and written per keyset
// page. Keeping it bounded keeps export memory flat regardless of book size.
const exportPageSize = 500

func (h *APIHandler) HandleExportInvoices(w http.ResponseWriter, r *http.Request) {
	userAddr, ok := GetUserAddress(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	status := r.URL.Query().Get("status")
	if status != "" && !isValidInvoiceStatus(status) {
		invalidStatusError(w)
		return
	}
	asset := r.URL.Query().Get("asset")
	if asset != "" && !isValidAssetContractID(asset) {
		http.Error(w, "invalid asset parameter: must be a Stellar asset contract ID (C...)", http.StatusBadRequest)
		return
	}
	from, ok := parseExportTimestamp(w, r, "from")
	if !ok {
		return
	}
	to, ok := parseExportTimestamp(w, r, "to")
	if !ok {
		return
	}
	if from > 0 && to > 0 && from > to {
		http.Error(w, "invalid created_at range: from must be less than or equal to to", http.StatusBadRequest)
		return
	}
	// Reject explicit issuer filter to avoid confusion; export is always scoped to caller.
	if issuer := r.URL.Query().Get("issuer"); issuer != "" && issuer != userAddr {
		http.Error(w, "forbidden: export is limited to the authenticated issuer", http.StatusForbidden)
		return
	}

	fn := h.exportInvoicesPageFn
	if fn == nil {
		fn = db.GetInvoicesCursor
	}

	// Fetch the first page before writing headers so a database failure can
	// still return a 500 status.
	invoices, nextCursor, err := fn(r.Context(), status, userAddr, asset, from, to, nil, exportPageSize)
	if err != nil {
		internalError(w, r, "failed to export invoices", err)
		return
	}

	filename := "invoices-" + time.Now().UTC().Format("20060102") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	cw := csv.NewWriter(w)
	header := []string{"id", "issuer", "buyer", "status", "face_value", "funded_amount", "funding_asset", "discount_bps", "due_date", "created_at", "funded_at", "shipped_at", "buyer_confirmed_at", "repaid_at"}
	if err := cw.Write(header); err != nil {
		return
	}

	for {
		for _, inv := range invoices {
			row := []string{
				csvSafe(inv.ID),
				csvSafe(inv.Issuer),
				csvSafe(inv.Buyer),
				csvSafe(inv.Status),
				csvSafe(inv.FaceValue),
				csvSafe(inv.FundedAmount),
				csvSafe(inv.FundingAsset),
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
		// Flush per page so rows stream to the client instead of buffering
		// the whole export in memory.
		cw.Flush()
		if err := cw.Error(); err != nil {
			slog.Warn("failed to stream invoice export", "error", err)
			return
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		if nextCursor == "" {
			return
		}
		after, err := db.DecodeInvoiceCursor(nextCursor)
		if err != nil {
			slog.Warn("failed to decode invoice export cursor", "error", err)
			return
		}
		invoices, nextCursor, err = fn(r.Context(), status, userAddr, asset, from, to, &after, exportPageSize)
		if err != nil {
			slog.Warn("failed to fetch next invoice export page", "error", err)
			return
		}
	}
}

func parseExportTimestamp(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return 0, true
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		http.Error(w, "invalid "+name+" parameter: must be a non-negative Unix timestamp", http.StatusBadRequest)
		return 0, false
	}
	return v, true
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
