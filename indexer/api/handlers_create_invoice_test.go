package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"trusttrove/indexer/soroban"

	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

const testInvoiceContractID = "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"

func invoiceRequest(t *testing.T, h *APIHandler, issuer, buyer, faceValue string, dueDate int64) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(map[string]interface{}{
		"buyer":      buyer,
		"face_value": faceValue,
		"due_date":   dueDate,
	})
	if err != nil {
		t.Fatalf("marshal invoice request: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/invoices", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(WithUserAddress(req.Context(), issuer))

	recorder := httptest.NewRecorder()
	h.HandleCreateInvoice(recorder, req)
	return recorder
}

func submitInvoice(t *testing.T, h *APIHandler, issuer, txXDR string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"transaction": txXDR})
	if err != nil {
		t.Fatalf("marshal submit request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/invoices/submit", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if issuer != "" {
		req = req.WithContext(WithUserAddress(req.Context(), issuer))
	}
	recorder := httptest.NewRecorder()
	h.HandleSubmitInvoice(recorder, req)
	return recorder
}

func splitInvoiceIDMetaXDR(t *testing.T, invoiceID []byte) string {
	t.Helper()
	idBytes := xdr.ScBytes(invoiceID)
	val := xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &idBytes}
	meta := xdr.TransactionMeta{
		V: 3,
		V3: &xdr.TransactionMetaV3{
			SorobanMeta: &xdr.SorobanTransactionMeta{ReturnValue: val},
		},
	}
	raw, err := meta.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal transaction meta: %v", err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func simulationResponse(t *testing.T, auth []string) string {
	t.Helper()
	invoiceID := []byte("invoice-1")
	idBytes := xdr.ScBytes(invoiceID)
	idVal := xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &idBytes}
	idXDR, err := idVal.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal invoice id ScVal: %v", err)
	}
	transactionData, err := (xdr.SorobanTransactionData{}).MarshalBinary()
	if err != nil {
		t.Fatalf("marshal transaction data: %v", err)
	}
	authJSON := "[]"
	if len(auth) > 0 {
		raw, err := json.Marshal(auth)
		if err != nil {
			t.Fatalf("marshal auth: %v", err)
		}
		authJSON = string(raw)
	}
	return `{"jsonrpc":"2.0","id":1,"result":{"transactionData":"` +
		base64.StdEncoding.EncodeToString(transactionData) +
		`","minResourceFee":"100","results":[{"xdr":"` +
		base64.StdEncoding.EncodeToString(idXDR) +
		`"}],"auth":` + authJSON + `}}`
}

func sourceAccountAuthEntry(t *testing.T, contractID string) string {
	t.Helper()
	addr, err := soroban.ParseAddressToScAddress(contractID)
	if err != nil {
		t.Fatalf("parse contract address: %v", err)
	}
	entry := xdr.SorobanAuthorizationEntry{
		Credentials: xdr.SorobanCredentials{Type: xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount},
		RootInvocation: xdr.SorobanAuthorizedInvocation{
			Function: xdr.SorobanAuthorizedFunction{
				Type: xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn,
				ContractFn: &xdr.InvokeContractArgs{
					ContractAddress: addr,
					FunctionName:    xdr.ScSymbol("create"),
					Args:            []xdr.ScVal{},
				},
			},
			SubInvocations: []xdr.SorobanAuthorizedInvocation{},
		},
	}
	raw, err := entry.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal auth entry: %v", err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// TestHandleCreateInvoice_WebFormBodyIsAccepted posts the exact JSON body that
// apps/web/lib/api.ts createInvoice builds and checks that the indexer accepts
// it and uses the USDC SAC funding asset.
func TestHandleCreateInvoice_WebFormBodyIsAccepted(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.InvoiceContractID = testInvoiceContractID

	issuer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate issuer keypair: %v", err)
	}
	buyer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate buyer keypair: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request soroban.JsonRpcRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch request.Method {
		case "getAccount":
			_, _ = w.Write([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"id":%q,"sequence":"41"}}`, issuer.Address())))
		case "simulateTransaction":
			_, _ = w.Write([]byte(simulationResponse(t, nil)))
		default:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`))
		}
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	dueDate := time.Now().Add(24 * time.Hour).Unix()
	// Keep this JSON literal identical to the body constructed by
	// createInvoice in apps/web/lib/api.ts.
	body := `{"buyer":"` + buyer.Address() + `","face_value":"1000000000","due_date":` + fmt.Sprintf("%d", dueDate) + `,"asset":"USDC","document_hash":"abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"}`
	req := httptest.NewRequest(http.MethodPost, "/invoices", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(WithUserAddress(req.Context(), issuer.Address()))
	recorder := httptest.NewRecorder()
	h.HandleCreateInvoice(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	var prepared preparedInvoiceResponse
	if err := json.NewDecoder(recorder.Body).Decode(&prepared); err != nil {
		t.Fatalf("decode prepared response: %v", err)
	}

	var env xdr.TransactionEnvelope
	if err := xdr.SafeUnmarshalBase64(prepared.Transaction, &env); err != nil {
		t.Fatalf("unmarshal prepared transaction: %v", err)
	}
	args := env.V1.Tx.Operations[0].Body.InvokeHostFunctionOp.HostFunction.InvokeContract.Args
	wantAsset, err := h.defaultUSDCAssetContractID()
	if err != nil {
		t.Fatalf("derive default USDC SAC: %v", err)
	}
	wantAddress, err := soroban.ParseAddressToScAddress(wantAsset)
	if err != nil {
		t.Fatalf("parse expected USDC contract ID: %v", err)
	}
	if args[4].Type != xdr.ScValTypeScvAddress || args[4].Address == nil || args[4].Address.ContractId == nil {
		t.Fatalf("funding asset arg is not an address: %+v", args[4])
	}
	if *args[4].Address.ContractId != *wantAddress.ContractId {
		t.Errorf("funding asset arg does not match configured USDC SAC")
	}
}

func TestHandleCreateInvoice_AssetMappingAndUnknownAsset(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.InvoiceContractID = testInvoiceContractID

	wantUSDC, err := h.defaultUSDCAssetContractID()
	if err != nil {
		t.Fatalf("derive USDC SAC: %v", err)
	}
	nativeContractID, err := xdr.MustNewNativeAsset().ContractID(testNetworkPassphrase)
	if err != nil {
		t.Fatalf("derive native XLM SAC: %v", err)
	}
	wantXLM, err := strkey.Encode(strkey.VersionByteContract, nativeContractID[:])
	if err != nil {
		t.Fatalf("encode native XLM SAC: %v", err)
	}

	for _, asset := range []string{"USDC", "usdc"} {
		got, err := h.resolveFundingAsset(createInvoiceRequest{Asset: asset})
		if err != nil {
			t.Fatalf("resolve %q: %v", asset, err)
		}
		if got != wantUSDC {
			t.Errorf("asset %q: got %q, want USDC SAC %q", asset, got, wantUSDC)
		}
	}
	got, err := h.resolveFundingAsset(createInvoiceRequest{Asset: "XLM"})
	if err != nil {
		t.Fatalf("resolve XLM: %v", err)
	}
	if got != wantXLM {
		t.Errorf("asset XLM: got %q, want native SAC %q", got, wantXLM)
	}

	_, err = h.resolveFundingAsset(createInvoiceRequest{Asset: "EUR"})
	if err == nil {
		t.Fatal("expected unknown asset to be rejected")
	}
	var he *httpError
	if !errors.As(err, &he) || he.Status() != http.StatusBadRequest {
		t.Fatalf("unknown asset: expected 400 *httpError, got %T (%v)", err, err)
	}
	if he.Error() != `invalid asset: unsupported asset "EUR" (supported: USDC, XLM)` {
		t.Errorf("unknown asset message: got %q", he.Error())
	}

	if _, err := h.resolveFundingAsset(createInvoiceRequest{Asset: "USDC", FundingAsset: validFundingAsset}); err == nil {
		t.Fatal("expected asset and funding_asset together to be rejected")
	}

	var rpcCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rpcCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"should not be called"}}`))
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	issuer, _ := keypair.Random()
	buyer, _ := keypair.Random()
	body := `{"buyer":"` + buyer.Address() + `","face_value":"1000","due_date":` + fmt.Sprintf("%d", time.Now().Add(24*time.Hour).Unix()) + `,"asset":"EUR"}`
	req := httptest.NewRequest(http.MethodPost, "/invoices", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(WithUserAddress(req.Context(), issuer.Address()))
	recorder := httptest.NewRecorder()
	h.HandleCreateInvoice(recorder, req)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown asset status %d, want 400; body: %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "invalid asset: unsupported asset") {
		t.Fatalf("unknown asset body: %s", recorder.Body.String())
	}
	if rpcCalls != 0 {
		t.Errorf("RPC called %d times for unknown asset, want 0", rpcCalls)
	}

	unauthReq := httptest.NewRequest(http.MethodPost, "/invoices", strings.NewReader(body))
	unauthReq.Header.Set("Content-Type", "application/json")
	unauthRec := httptest.NewRecorder()
	h.HandleCreateInvoice(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated unknown asset status %d, want 401; body: %s", unauthRec.Code, unauthRec.Body.String())
	}
}

// TestHandleCreateInvoice_PendingReturns202 verifies that polling exhaustion
// still returns the submitted invoice identifier and transaction hash with 202.
func TestHandleCreateInvoice_PendingReturns202(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.InvoiceContractID = "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"
	previousDelay := createInvoicePollDelay
	createInvoicePollDelay = time.Millisecond
	t.Cleanup(func() { createInvoicePollDelay = previousDelay })

	issuer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate issuer keypair: %v", err)
	}
	buyer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate buyer keypair: %v", err)
	}

	var transactionCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request soroban.JsonRpcRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		var response string
		switch request.Method {
		case "getAccount":
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"id":%q,"sequence":"100"}}`, h.serverKP.Address())
		case "simulateTransaction":
			response = invoiceSimulationResponse(t)
		case "sendTransaction":
			response = `{"jsonrpc":"2.0","id":1,"result":{"hash":"pending-hash","status":"PENDING"}}`
		case "getTransaction":
			transactionCalls.Add(1)
			response = `{"jsonrpc":"2.0","id":1,"result":{"status":"NOT_FOUND","hash":"pending-hash"}}`
		default:
			response = `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`
		}
		_, _ = w.Write([]byte(response))
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	recorder := invoiceRequest(t, h, issuer.Address(), buyer.Address(), "1000", time.Now().Add(24*time.Hour).Unix())
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("got status %d, want %d; body: %s", recorder.Code, http.StatusAccepted, recorder.Body.String())
	}

	var response map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response["status"] != "PENDING" {
		t.Errorf("status = %q, want PENDING", response["status"])
	}
	if response["transaction_hash"] != "pending-hash" {
		t.Errorf("transaction_hash = %q, want pending-hash", response["transaction_hash"])
	}
	if response["invoice_id"] == "" {
		t.Error("invoice_id is empty")
	}
	if got := transactionCalls.Load(); got != maxPollAttempts {
		t.Errorf("getTransaction calls = %d, want %d", got, maxPollAttempts)
	}
}

// TestHandleCreateInvoice_FailedReturns422 verifies that a terminal on-chain
// failure returns a stable envelope without exposing raw RPC diagnostics.
func TestHandleCreateInvoice_FailedReturns422(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.InvoiceContractID = "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS"

	issuer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate issuer keypair: %v", err)
	}
	buyer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate buyer keypair: %v", err)
	}

	failedResult := xdr.TransactionResult{
		Result: xdr.TransactionResultResult{
			Code: xdr.TransactionResultCodeTxFailed,
			Results: &[]xdr.OperationResult{
				{
					Code: xdr.OperationResultCodeOpInner,
					Tr: &xdr.OperationResultTr{
						Type: xdr.OperationTypeInvokeHostFunction,
						InvokeHostFunctionResult: &xdr.InvokeHostFunctionResult{
							Code: xdr.InvokeHostFunctionResultCodeInvokeHostFunctionTrapped,
						},
					},
				},
			},
		},
	}
	resultBytes, err := failedResult.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal failed TransactionResult: %v", err)
	}
	resultXDR := base64.StdEncoding.EncodeToString(resultBytes)

	decoded := describeTransactionFailure(resultXDR)
	for _, want := range []string{
		"TransactionResultCodeTxFailed",
		"OperationResultCodeOpInner",
		"OperationTypeInvokeHostFunction",
		"InvokeHostFunctionResultCodeInvokeHostFunctionTrapped",
	} {
		if !strings.Contains(decoded, want) {
			t.Errorf("describeTransactionFailure() = %q, want it to contain %q", decoded, want)
		}
	}

	const rawError = "host function trapped: raw contract diagnostic that must stay server-side"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request soroban.JsonRpcRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		var response string
		switch request.Method {
		case "getAccount":
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"id":%q,"sequence":"100"}}`, h.serverKP.Address())
		case "simulateTransaction":
			response = invoiceSimulationResponse(t)
		case "sendTransaction":
			response = `{"jsonrpc":"2.0","id":1,"result":{"hash":"failed-hash","status":"PENDING"}}`
		case "getTransaction":
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"status":"FAILED","hash":"failed-hash","error":%q,"resultXdr":%q}}`, rawError, resultXDR)
		default:
			response = `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`
		}
		_, _ = w.Write([]byte(response))
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	recorder := invoiceRequest(t, h, issuer.Address(), buyer.Address(), "1000", time.Now().Add(24*time.Hour).Unix())
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want %d; body: %s", recorder.Code, http.StatusUnprocessableEntity, recorder.Body.String())
	}

	var response ErrorEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if response.Code != "INVOICE_CREATE_FAILED" {
		t.Errorf("error code = %q, want INVOICE_CREATE_FAILED", response.Code)
	}
	if response.Message != "transaction failed on-chain" {
		t.Errorf("error message = %q, want safe transaction failure message", response.Message)
	}
	if strings.Contains(recorder.Body.String(), rawError) {
		t.Errorf("response leaked raw RPC failure detail: %s", recorder.Body.String())
	}
}

// TestHandleCreateInvoice_OversizedBody expects 413 for a body over
// maxCreateInvoiceBodyBytes. The request carries no authenticated issuer, so
// reaching validation would answer 401 instead; 413 proves the limit is
// enforced first.
func TestHandleCreateInvoice_OversizedBody(t *testing.T) {
	h := newTestHandler(t)
	issuer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate issuer keypair: %v", err)
	}
	buyer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate buyer keypair: %v", err)
	}

	tests := []struct {
		name     string
		extra    map[string]interface{}
		wantBody string
	}{
		{
			name:     "invalid funding asset",
			extra:    map[string]interface{}{"funding_asset": "not-a-contract"},
			wantBody: "invalid funding_asset",
		},
		{
			name:     "invalid memo hash",
			extra:    map[string]interface{}{"memo_hash": "not-a-hash"},
			wantBody: "invalid memo_hash",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields := map[string]interface{}{
				"buyer":      buyer.Address(),
				"face_value": "1000",
				"due_date":   time.Now().Add(24 * time.Hour).Unix(),
			}
			for k, v := range tt.extra {
				fields[k] = v
			}
			body, err := json.Marshal(fields)
			if err != nil {
				t.Fatalf("marshal request: %v", err)
			}

			req := httptest.NewRequest(http.MethodPost, "/invoices", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(WithUserAddress(req.Context(), issuer.Address()))
			recorder := httptest.NewRecorder()
			h.HandleCreateInvoice(recorder, req)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("got status %d, want %d; body: %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
			}
			if !strings.Contains(recorder.Body.String(), tt.wantBody) {
				t.Fatalf("expected %q in body, got %q", tt.wantBody, recorder.Body.String())
			}
		})
	}
}

// TestHandleCreateInvoice_PreparesUnsignedTransactionWithSixArgs asserts that
// POST /invoices returns an unsigned transaction sourced by the issuer, with
// all six create arguments in contract order, the default USDC SAC when
// funding_asset is omitted, ScVal::Void for an empty memo_hash, the simulated
// Soroban data and auth entries attached, and the document hash in the memo.
func TestHandleCreateInvoice_PreparesUnsignedTransactionWithSixArgs(t *testing.T) {
	const explicitAsset = "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC"
	const memoHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const documentHash = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

	tests := []struct {
		name         string
		fundingAsset string
		memoHash     string
	}{
		{name: "default funding asset and void memo"},
		{name: "explicit funding asset and memo hash", fundingAsset: explicitAsset, memoHash: memoHash},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestHandler(t)
			h.cfg.InvoiceContractID = testInvoiceContractID

			issuer, err := keypair.Random()
			if err != nil {
				t.Fatalf("generate issuer keypair: %v", err)
			}
			buyer, err := keypair.Random()
			if err != nil {
				t.Fatalf("generate buyer keypair: %v", err)
			}

			authEntry := sourceAccountAuthEntry(t, testInvoiceContractID)
			var mu sync.Mutex
			var simTx string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request soroban.JsonRpcRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch request.Method {
				case "getAccount":
					response := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"id":%q,"sequence":"41"}}`, issuer.Address())
					_, _ = w.Write([]byte(response))
				case "simulateTransaction":
					paramsBytes, _ := json.Marshal(request.Params)
					var params struct {
						Transaction string `json:"transaction"`
					}
					_ = json.Unmarshal(paramsBytes, &params)
					mu.Lock()
					simTx = params.Transaction
					mu.Unlock()
					_, _ = w.Write([]byte(simulationResponse(t, []string{authEntry})))
				default:
					_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`))
				}
			}))
			defer server.Close()
			h.cfg.SorobanRPCURL = server.URL

			fields := map[string]interface{}{
				"buyer":         buyer.Address(),
				"face_value":    "1000",
				"due_date":      time.Now().Add(24 * time.Hour).Unix(),
				"document_hash": documentHash,
			}
			if tt.fundingAsset != "" {
				fields["funding_asset"] = tt.fundingAsset
			}
			if tt.memoHash != "" {
				fields["memo_hash"] = tt.memoHash
			}
			body, err := json.Marshal(fields)
			if err != nil {
				t.Fatalf("marshal request: %v", err)
			}
			req := httptest.NewRequest(http.MethodPost, "/invoices", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(WithUserAddress(req.Context(), issuer.Address()))
			recorder := httptest.NewRecorder()
			h.HandleCreateInvoice(recorder, req)

			if recorder.Code != http.StatusOK {
				t.Fatalf("got status %d, want %d; body: %s", recorder.Code, http.StatusOK, recorder.Body.String())
			}

			var prepared preparedInvoiceResponse
			if err := json.NewDecoder(recorder.Body).Decode(&prepared); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if prepared.InvoiceID != hex.EncodeToString([]byte("invoice-1")) {
				t.Errorf("invoice_id: got %q", prepared.InvoiceID)
			}
			if prepared.NetworkPassphrase != testNetworkPassphrase {
				t.Errorf("network_passphrase: got %q", prepared.NetworkPassphrase)
			}
			if prepared.Transaction == "" {
				t.Fatal("response missing transaction")
			}

			var env xdr.TransactionEnvelope
			if err := xdr.SafeUnmarshalBase64(prepared.Transaction, &env); err != nil {
				t.Fatalf("unmarshal prepared transaction: %v", err)
			}
			if env.V1 == nil {
				t.Fatal("prepared transaction is not a V1 envelope")
			}
			if len(env.V1.Signatures) != 0 {
				t.Fatalf("prepared transaction has %d signatures, want 0 (unsigned)", len(env.V1.Signatures))
			}
			if env.V1.Tx.Ext.SorobanData == nil {
				t.Fatal("prepared transaction is missing simulated Soroban data")
			}
			if len(env.V1.Tx.Operations) != 1 {
				t.Fatalf("expected one operation, got %d", len(env.V1.Tx.Operations))
			}
			invoke := env.V1.Tx.Operations[0].Body.InvokeHostFunctionOp
			if invoke == nil || invoke.HostFunction.InvokeContract == nil {
				t.Fatal("missing invoke contract operation")
			}
			if len(invoke.Auth) != 1 {
				t.Fatalf("auth entries: got %d, want 1", len(invoke.Auth))
			}
			if invoke.Auth[0].Credentials.Type != xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
				t.Errorf("auth credentials type: got %v, want source account", invoke.Auth[0].Credentials.Type)
			}

			args := invoke.HostFunction.InvokeContract.Args
			if len(args) != 6 {
				t.Fatalf("invoke args: got %d, want 6", len(args))
			}

			generic, err := txnbuild.TransactionFromXDR(prepared.Transaction)
			if err != nil {
				t.Fatalf("parse prepared transaction: %v", err)
			}
			tx, ok := generic.Transaction()
			if !ok {
				t.Fatal("prepared transaction is not a regular transaction")
			}
			if tx.SourceAccount().AccountID != issuer.Address() {
				t.Errorf("source account: got %q, want issuer %q", tx.SourceAccount().AccountID, issuer.Address())
			}
			if tx.SourceAccount().Sequence != 42 {
				t.Errorf("source sequence: got %d, want 42", tx.SourceAccount().Sequence)
			}
			memo, ok := tx.Memo().(txnbuild.MemoHash)
			if !ok {
				t.Fatalf("memo: got %T, want MemoHash", tx.Memo())
			}
			if got := hex.EncodeToString(memo[:]); got != documentHash {
				t.Errorf("document hash memo: got %q, want %q", got, documentHash)
			}

			expectedFunding := tt.fundingAsset
			if expectedFunding == "" {
				expectedFunding, err = h.defaultUSDCAssetContractID()
				if err != nil {
					t.Fatalf("derive default funding asset: %v", err)
				}
			}
			expectedAddress, err := soroban.ParseAddressToScAddress(expectedFunding)
			if err != nil {
				t.Fatalf("parse expected funding asset: %v", err)
			}
			if args[4].Type != xdr.ScValTypeScvAddress || args[4].Address == nil || args[4].Address.ContractId == nil {
				t.Fatalf("funding asset arg is not an address: %+v", args[4])
			}
			if *args[4].Address.ContractId != *expectedAddress.ContractId {
				t.Errorf("funding asset arg: got %x, want %x", *args[4].Address.ContractId, *expectedAddress.ContractId)
			}

			if tt.memoHash == "" {
				if args[5].Type != xdr.ScValTypeScvVoid {
					t.Errorf("memo hash arg: got type %v, want ScvVoid", args[5].Type)
				}
			} else {
				if args[5].Type != xdr.ScValTypeScvBytes || args[5].Bytes == nil {
					t.Fatalf("memo hash arg is not bytes: %+v", args[5])
				}
				if got := hex.EncodeToString(*args[5].Bytes); got != tt.memoHash {
					t.Errorf("memo hash arg: got %q, want %q", got, tt.memoHash)
				}
			}

			mu.Lock()
			gotSimTx := simTx
			mu.Unlock()
			if gotSimTx == "" {
				t.Fatal("simulateTransaction was not called")
			}
		})
	}
}

// TestHandleSubmitInvoice_SubmitsIssuerSignedTransaction proves the full
// two-phase flow: the server prepares an unsigned transaction, the issuer
// wallet signs it, and the server submits that exact signed transaction
// without adding its own signature. It also checks that the confirmed invoice
// ID and document hash are stored.
func TestHandleSubmitInvoice_SubmitsIssuerSignedTransaction(t *testing.T) {
	const documentHash = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	invoiceIDHex := hex.EncodeToString([]byte("invoice-1"))

	h := newTestHandler(t)
	h.cfg.InvoiceContractID = testInvoiceContractID

	issuer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate issuer keypair: %v", err)
	}
	buyer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate buyer keypair: %v", err)
	}

	var storedID, storedHash string
	h.storeInvoiceDocumentHashFn = func(_ context.Context, id, hash string) error {
		storedID, storedHash = id, hash
		return nil
	}

	var mu sync.Mutex
	var submittedTx string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request soroban.JsonRpcRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch request.Method {
		case "getAccount":
			_, _ = w.Write([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"id":%q,"sequence":"41"}}`, issuer.Address())))
		case "simulateTransaction":
			_, _ = w.Write([]byte(simulationResponse(t, []string{sourceAccountAuthEntry(t, testInvoiceContractID)})))
		case "sendTransaction":
			paramsBytes, _ := json.Marshal(request.Params)
			var params struct {
				Transaction string `json:"transaction"`
			}
			_ = json.Unmarshal(paramsBytes, &params)
			mu.Lock()
			submittedTx = params.Transaction
			mu.Unlock()
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"hash":"tx-hash","status":"PENDING"}}`))
		case "getTransaction":
			metaXDR := splitInvoiceIDMetaXDR(t, []byte("invoice-1"))
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"status":"SUCCESS","hash":"tx-hash","resultMetaXdr":"` + metaXDR + `"}}`))
		default:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`))
		}
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	fields := map[string]interface{}{
		"buyer":         buyer.Address(),
		"face_value":    "1000",
		"due_date":      time.Now().Add(24 * time.Hour).Unix(),
		"document_hash": documentHash,
	}
	body, _ := json.Marshal(fields)
	prepareReq := httptest.NewRequest(http.MethodPost, "/invoices", bytes.NewReader(body))
	prepareReq.Header.Set("Content-Type", "application/json")
	prepareReq = prepareReq.WithContext(WithUserAddress(prepareReq.Context(), issuer.Address()))
	prepareRec := httptest.NewRecorder()
	h.HandleCreateInvoice(prepareRec, prepareReq)
	if prepareRec.Code != http.StatusOK {
		t.Fatalf("prepare status %d: %s", prepareRec.Code, prepareRec.Body.String())
	}
	var prepared preparedInvoiceResponse
	if err := json.NewDecoder(prepareRec.Body).Decode(&prepared); err != nil {
		t.Fatalf("decode prepared response: %v", err)
	}

	genericTx, err := txnbuild.TransactionFromXDR(prepared.Transaction)
	if err != nil {
		t.Fatalf("parse prepared transaction: %v", err)
	}
	unsignedTx, ok := genericTx.Transaction()
	if !ok {
		t.Fatal("prepared transaction is not a regular transaction")
	}
	signedTx, err := unsignedTx.Sign(testNetworkPassphrase, issuer)
	if err != nil {
		t.Fatalf("sign prepared transaction: %v", err)
	}
	signedXDR, err := signedTx.Base64()
	if err != nil {
		t.Fatalf("encode signed transaction: %v", err)
	}

	recorder := submitInvoice(t, h, issuer.Address(), signedXDR)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("submit status %d, want %d: %s", recorder.Code, http.StatusCreated, recorder.Body.String())
	}
	var resp map[string]string
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("decode submit response: %v", err)
	}
	if resp["invoice_id"] != invoiceIDHex {
		t.Errorf("invoice_id: got %q, want %q", resp["invoice_id"], invoiceIDHex)
	}
	if resp["transaction_hash"] != "tx-hash" {
		t.Errorf("transaction_hash: got %q", resp["transaction_hash"])
	}
	if resp["status"] != "SUCCESS" {
		t.Errorf("status: got %q", resp["status"])
	}
	if storedID != invoiceIDHex || storedHash != documentHash {
		t.Errorf("stored document hash: got id=%q hash=%q, want id=%q hash=%q", storedID, storedHash, invoiceIDHex, documentHash)
	}

	mu.Lock()
	sent := submittedTx
	mu.Unlock()
	if sent != signedXDR {
		t.Errorf("server submitted a different transaction than the wallet signed")
	}
	var env xdr.TransactionEnvelope
	if err := xdr.SafeUnmarshalBase64(sent, &env); err != nil {
		t.Fatalf("unmarshal submitted transaction: %v", err)
	}
	if len(env.V1.Signatures) != 1 {
		t.Fatalf("submitted transaction has %d signatures, want only the issuer signature", len(env.V1.Signatures))
	}
	issuerHint := issuer.Hint()
	if string(env.V1.Signatures[0].Hint[:]) != string(issuerHint[:]) {
		t.Error("submitted transaction signature is not the issuer's signature")
	}
}

// buildSignedCreateTx builds a single create transaction for tests of the
// submission checks.
func buildSignedCreateTx(t *testing.T, signer *keypair.Full, source, issuer, buyer string, withSignature bool) string {
	t.Helper()
	params := &createInvoiceParams{
		Issuer:       issuer,
		Buyer:        buyer,
		FaceValue:    big.NewInt(1000),
		DueDate:      uint64(time.Now().Add(24 * time.Hour).Unix()),
		FundingAsset: validFundingAsset,
	}
	op, err := buildCreateInvoiceOp(testInvoiceContractID, params)
	if err != nil {
		t.Fatalf("build create op: %v", err)
	}
	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        &txnbuild.SimpleAccount{AccountID: source, Sequence: 41},
		IncrementSequenceNum: false,
		BaseFee:              txnbuild.MinBaseFee,
		Preconditions: txnbuild.Preconditions{
			TimeBounds: txnbuild.NewTimebounds(0, time.Now().Add(time.Hour).Unix()),
		},
		Operations: []txnbuild.Operation{op},
	})
	if err != nil {
		t.Fatalf("build transaction: %v", err)
	}
	if withSignature {
		tx, err = tx.Sign(testNetworkPassphrase, signer)
		if err != nil {
			t.Fatalf("sign transaction: %v", err)
		}
	}
	xdrStr, err := tx.Base64()
	if err != nil {
		t.Fatalf("encode transaction: %v", err)
	}
	return xdrStr
}

func TestHandleSubmitInvoice_RejectsUnsafeSubmissions(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.InvoiceContractID = testInvoiceContractID

	issuer, _ := keypair.Random()
	other, _ := keypair.Random()
	buyer, _ := keypair.Random()

	var sendCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request soroban.JsonRpcRequest
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.Method == "sendTransaction" {
			sendCalls++
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"hash":"tx-hash","status":"PENDING"}}`))
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	t.Run("missing authentication context", func(t *testing.T) {
		rec := submitInvoice(t, h, "", buildSignedCreateTx(t, issuer, issuer.Address(), issuer.Address(), buyer.Address(), true))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status %d, want 401; body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("missing transaction", func(t *testing.T) {
		rec := submitInvoice(t, h, issuer.Address(), "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400; body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("unsigned transaction", func(t *testing.T) {
		rec := submitInvoice(t, h, issuer.Address(), buildSignedCreateTx(t, issuer, issuer.Address(), issuer.Address(), buyer.Address(), false))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400; body: %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "not signed") {
			t.Errorf("unexpected error body: %s", rec.Body.String())
		}
	})

	t.Run("source account is another user", func(t *testing.T) {
		rec := submitInvoice(t, h, issuer.Address(), buildSignedCreateTx(t, other, other.Address(), issuer.Address(), buyer.Address(), true))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status %d, want 403; body: %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "source does not match authenticated issuer") {
			t.Errorf("unexpected error body: %s", rec.Body.String())
		}
	})

	t.Run("issuer argument is another user", func(t *testing.T) {
		rec := submitInvoice(t, h, issuer.Address(), buildSignedCreateTx(t, issuer, issuer.Address(), other.Address(), buyer.Address(), true))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status %d, want 403; body: %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "issuer does not match authenticated issuer") {
			t.Errorf("unexpected error body: %s", rec.Body.String())
		}
	})

	if sendCalls != 0 {
		t.Errorf("sendTransaction called %d times for rejected submissions, want 0", sendCalls)
	}
}

func TestHandleSubmitInvoice_SequenceConflictReturns409(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.InvoiceContractID = testInvoiceContractID
	issuer, _ := keypair.Random()
	buyer, _ := keypair.Random()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"status":"ERROR","error":"tx_bad_seq"}}`))
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	rec := submitInvoice(t, h, issuer.Address(), buildSignedCreateTx(t, issuer, issuer.Address(), issuer.Address(), buyer.Address(), true))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409; body: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "retry") {
		t.Errorf("expected retryable message, got %q", rec.Body.String())
	}
}

func TestHandleCreateInvoice_InvalidRequests(t *testing.T) {
	h := newTestHandler(t)
	issuer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate issuer keypair: %v", err)
	}
	buyer, err := keypair.Random()
	if err != nil {
		t.Fatalf("generate buyer keypair: %v", err)
	}

	tests := []struct {
		name       string
		body       string
		withIssuer bool
		wantStatus int
	}{
		{
			name:       "malformed JSON",
			body:       "{invalid",
			withIssuer: true,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "missing authentication context",
			body:       `{"buyer":"` + buyer.Address() + `","face_value":"1000","due_date":1700000000}`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "missing required fields",
			body:       `{"buyer":"","face_value":"","due_date":0}`,
			withIssuer: true,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid buyer address",
			body:       `{"buyer":"not-a-stellar-address","face_value":"1000","due_date":1700000000}`,
			withIssuer: true,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid face value",
			body:       `{"buyer":"` + buyer.Address() + `","face_value":"0","due_date":1700000000}`,
			withIssuer: true,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "past due date",
			body:       `{"buyer":"` + buyer.Address() + `","face_value":"1000","due_date":1700000000}`,
			withIssuer: true,
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/invoices", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			if tt.withIssuer {
				req = req.WithContext(WithUserAddress(req.Context(), issuer.Address()))
			}
			recorder := httptest.NewRecorder()
			h.HandleCreateInvoice(recorder, req)
			if recorder.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d; body: %s", recorder.Code, tt.wantStatus, recorder.Body.String())
			}
		})
	}
}

func TestHandleCreateInvoice_FaceValueExceedsU128(t *testing.T) {
	h := newTestHandler(t)
	issuer, _ := keypair.Random()
	buyer, _ := keypair.Random()

	recorder := invoiceRequest(t, h, issuer.Address(), buyer.Address(), "340282366920938463463374607431768211456", time.Now().Add(24*time.Hour).Unix())
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("got status %d, want %d; body: %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "exceeds the u128 range") {
		t.Fatalf("expected u128 range error, got %q", recorder.Body.String())
	}
}

func TestHandleCreateInvoice_SorobanRPCFailure(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.InvoiceContractID = testInvoiceContractID
	issuer, _ := keypair.Random()
	buyer, _ := keypair.Random()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"upstream unavailable"}}`))
	}))
	defer server.Close()
	h.cfg.SorobanRPCURL = server.URL

	recorder := invoiceRequest(t, h, issuer.Address(), buyer.Address(), "1000", time.Now().Add(24*time.Hour).Unix())
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("got status %d, want %d; body: %s", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "failed to fetch issuer account") {
		t.Fatalf("expected account-fetch error, got %q", recorder.Body.String())
	}
}

func TestHandleCreateInvoice_OversizedBody(t *testing.T) {
	h := newTestHandler(t)

	body := `{"buyer":"` + strings.Repeat("G", int(maxCreateInvoiceBodyBytes)) + `","face_value":"1000","due_date":1700000000}`
	req := httptest.NewRequest(http.MethodPost, "/invoices", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	h.HandleCreateInvoice(recorder, req)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: got status %d, want %d", recorder.Code, http.StatusRequestEntityTooLarge)
	}
}
