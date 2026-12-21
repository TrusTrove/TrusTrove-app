package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"trusttrove/indexer/db"
)

func TestHandleExportInvoices(t *testing.T) {
	issuer := "GBA3B74YLHZPDBAEWQMN7JV6SNM6O245JJJQXSLIEDNUGEJ6YCJS5RZ6"
	h := readonlyTestHandler(t)
	h.exportInvoicesForIssuerFn = func(_ context.Context, gotIssuer, status, asset string) ([]*db.DbInvoice, error) {
		if gotIssuer != issuer || status != "Funded" || asset != "" {
			t.Fatalf("unexpected args: %s %s %s", gotIssuer, status, asset)
		}
		return []*db.DbInvoice{{ID: "=1", Issuer: issuer, Buyer: "G...", Status: "Funded", FaceValue: "100", FundedAmount: "90", DueDate: 1, CreatedAt: 2}}, nil
	}

	req := httptest.NewRequest(http.MethodGet, "/invoices/export?status=Funded", nil)
	req = req.WithContext(WithUserAddress(req.Context(), issuer))
	rr := httptest.NewRecorder()
	h.HandleExportInvoices(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Fatalf("content-type=%q", ct)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "'=1") {
		t.Fatalf("formula not escaped: %s", body)
	}
	if !strings.Contains(body, "id,issuer,buyer") {
		t.Fatalf("missing header: %s", body)
	}

	// permission boundary: unauthenticated
	rr2 := httptest.NewRecorder()
	h.HandleExportInvoices(rr2, httptest.NewRequest(http.MethodGet, "/invoices/export", nil))
	if rr2.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d", rr2.Code)
	}
}
