package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"trusttrove/indexer/db"

	"github.com/stellar/go-stellar-sdk/keypair"
)

func TestHandleGetIssuerReceivablesAging(t *testing.T) {
	issuerKP, _ := keypair.Random()
	issuer := issuerKP.Address()

	t.Run("happy path", func(t *testing.T) {
		h := readonlyTestHandler(t)
		h.getIssuerAgingFn = func(_ context.Context, gotIssuer string, asOf int64) (*db.ReceivablesAgingSummary, error) {
			if gotIssuer != issuer {
				t.Fatalf("issuer=%q", gotIssuer)
			}
			if asOf != 1000 {
				t.Fatalf("asOf=%d", asOf)
			}
			max30 := 30
			return &db.ReceivablesAgingSummary{
				Issuer: issuer, AsOfUnix: asOf, Timezone: "UTC",
				StatusFilter:      []string{"Funded", "Active", "Confirmed"},
				TotalInvoiceCount: 1, TotalOutstandingFaceValue: "100", TotalOutstandingFunded: "80",
				Buckets: []db.AgingBucket{{Label: "0-30 days past due", MinDays: 0, MaxDays: &max30, InvoiceCount: 1, OutstandingFace: "100", OutstandingFund: "80"}},
			}, nil
		}
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/invoices/aging?issuer="+issuer+"&as_of=1000", nil)
		h.HandleGetIssuerReceivablesAging(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
		var got db.ReceivablesAgingSummary
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.TotalOutstandingFunded != "80" || len(got.Buckets) != 1 {
			t.Fatalf("unexpected response: %+v", got)
		}
	})

	t.Run("missing issuer", func(t *testing.T) {
		h := readonlyTestHandler(t)
		rr := httptest.NewRecorder()
		h.HandleGetIssuerReceivablesAging(rr, httptest.NewRequest(http.MethodGet, "/invoices/aging", nil))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status=%d", rr.Code)
		}
	})

	t.Run("invalid issuer", func(t *testing.T) {
		h := readonlyTestHandler(t)
		rr := httptest.NewRecorder()
		h.HandleGetIssuerReceivablesAging(rr, httptest.NewRequest(http.MethodGet, "/invoices/aging?issuer=nope", nil))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status=%d", rr.Code)
		}
	})
}

func TestHandleGetPoolExposureByBuyer(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		h := readonlyTestHandler(t)
		h.getPoolExposureByBuyerFn = func(_ context.Context, asOf int64) (*db.BuyerExposureResponse, error) {
			return &db.BuyerExposureResponse{
				AsOfUnix: asOf, Timezone: "UTC", StatusFilter: []string{"Funded", "Active", "Confirmed"},
				TotalFundedPrincipal: "100", TotalInvoiceCount: 2,
				Buyers: []db.BuyerExposure{{Buyer: "GBUYER", ActiveFundedPrincipal: "100", InvoiceCount: 2, ShareBps: 10000}},
			}, nil
		}
		rr := httptest.NewRecorder()
		h.HandleGetPoolExposureByBuyer(rr, httptest.NewRequest(http.MethodGet, "/pool/exposure/by-buyer?as_of=5", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
		var got db.BuyerExposureResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Buyers) != 1 || got.Buyers[0].ShareBps != 10000 {
			t.Fatalf("unexpected response: %+v", got)
		}
	})

	t.Run("invalid as_of", func(t *testing.T) {
		h := readonlyTestHandler(t)
		rr := httptest.NewRecorder()
		h.HandleGetPoolExposureByBuyer(rr, httptest.NewRequest(http.MethodGet, "/pool/exposure/by-buyer?as_of=bad", nil))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status=%d", rr.Code)
		}
	})
}

func TestHandleGetPoolMaturityLadder(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		h := readonlyTestHandler(t)
		h.getPoolMaturityLadderFn = func(_ context.Context, asOf int64) (*db.MaturityLadderResponse, error) {
			return &db.MaturityLadderResponse{
				AsOfUnix: asOf, Timezone: "UTC", StatusFilter: []string{"Funded", "Active", "Confirmed"},
				TotalActiveFundedPrincipal: "50", TotalInvoiceCount: 1,
				Buckets: []db.MaturityBucket{{Label: "Overdue", InvoiceCount: 1, OutstandingFund: "50"}},
			}, nil
		}
		rr := httptest.NewRecorder()
		h.HandleGetPoolMaturityLadder(rr, httptest.NewRequest(http.MethodGet, "/pool/maturity-ladder?as_of=5", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
		var got db.MaturityLadderResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.TotalActiveFundedPrincipal != "50" || got.Buckets[0].Label != "Overdue" {
			t.Fatalf("unexpected response: %+v", got)
		}
	})

	t.Run("empty default", func(t *testing.T) {
		h := readonlyTestHandler(t)
		h.getPoolMaturityLadderFn = func(_ context.Context, _ int64) (*db.MaturityLadderResponse, error) {
			return &db.MaturityLadderResponse{Timezone: "UTC", TotalActiveFundedPrincipal: "0", Buckets: []db.MaturityBucket{}}, nil
		}
		rr := httptest.NewRecorder()
		h.HandleGetPoolMaturityLadder(rr, httptest.NewRequest(http.MethodGet, "/pool/maturity-ladder", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("status=%d", rr.Code)
		}
	})
}

func TestHandleGetLPCashFlow(t *testing.T) {
	addrKP, _ := keypair.Random()
	addr := addrKP.Address()
	t.Run("happy path", func(t *testing.T) {
		h := readonlyTestHandler(t)
		next := "next"
		h.getLPCashFlowFn = func(_ context.Context, gotAddr string, after *db.LPCashFlowCursor, limit int) (*db.LPCashFlowResponse, error) {
			if gotAddr != addr || limit != 10 || after != nil {
				t.Fatalf("got addr=%s limit=%d after=%v", gotAddr, limit, after)
			}
			return &db.LPCashFlowResponse{Address: addr, Limit: 10, NextCursor: &next, Data: []db.LPCashFlowEvent{{ID: 1, EventID: "e1", EventType: "lp_deposited", Amount: "100", Shares: "99", Ledger: 7, LedgerClosedAt: 100, TransactionRef: "e1", ContractID: "C"}}}, nil
		}
		req := withURLParams(httptest.NewRequest(http.MethodGet, "/lp/"+addr+"/cash-flow?limit=10", nil), map[string]string{"address": addr})
		rr := httptest.NewRecorder()
		h.HandleGetLPCashFlow(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
		}
		var got db.LPCashFlowResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Data) != 1 || got.Data[0].TransactionRef != "e1" || got.NextCursor == nil {
			t.Fatalf("unexpected response: %+v", got)
		}
	})

	t.Run("invalid address", func(t *testing.T) {
		h := readonlyTestHandler(t)
		req := withURLParams(httptest.NewRequest(http.MethodGet, "/lp/bad/cash-flow", nil), map[string]string{"address": "bad"})
		rr := httptest.NewRecorder()
		h.HandleGetLPCashFlow(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status=%d", rr.Code)
		}
	})

	t.Run("invalid cursor", func(t *testing.T) {
		h := readonlyTestHandler(t)
		req := withURLParams(httptest.NewRequest(http.MethodGet, "/lp/"+addr+"/cash-flow?cursor=not-base64!!", nil), map[string]string{"address": addr})
		rr := httptest.NewRecorder()
		h.HandleGetLPCashFlow(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status=%d", rr.Code)
		}
	})
}
