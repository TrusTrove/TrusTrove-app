package api

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"trusttrove/indexer/soroban"

	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// maxPollAttempts bounds how long HandleSubmitInvoice waits for a submitted
// transaction to reach a terminal state before giving up.
const maxPollAttempts = 30

// maxFaceValueDigits caps the length of the decimal face_value string accepted
// by validateCreateInvoiceRequest before it is parsed with big.Int. The u128
// range needs at most 39 digits; 40 leaves headroom for leading zeros while
// rejecting arbitrarily long inputs before any big-int work happens.
const maxFaceValueDigits = 40

// maxDueDateHorizonSeconds is the maximum accepted window for due_date, measured
// from the time the request is validated. Anything further in the future is
// rejected with 400 before the server spends fees on simulation/submission.
// 5 years covers realistic trade-finance payment terms.
const maxDueDateHorizonSeconds int64 = 5 * 365 * 24 * 60 * 60

// createInvoicePollDelay is the pause between getTransaction polls. It is a
// variable so tests can shorten the confirmation wait.
var createInvoicePollDelay = 1 * time.Second

// createInvoiceRequest is the JSON body accepted by POST /invoices.
type createInvoiceRequest struct {
	Buyer        string `json:"buyer"`
	FaceValue    string `json:"face_value"`
	DueDate      int64  `json:"due_date"`
	DocumentHash string `json:"document_hash,omitempty"`
	Asset        string `json:"asset,omitempty"`
	FundingAsset string `json:"funding_asset,omitempty"`
	MemoHash     string `json:"memo_hash,omitempty"`
}

// submitInvoiceRequest is the JSON body accepted by POST /invoices/submit.
type submitInvoiceRequest struct {
	Transaction string `json:"transaction"`
}

// preparedInvoiceResponse is returned by POST /invoices. The transaction is
// unsigned and uses the authenticated issuer as its source account. The wallet
// signs it and sends it back to POST /invoices/submit.
type preparedInvoiceResponse struct {
	InvoiceID         string `json:"invoice_id"`
	Transaction       string `json:"transaction"`
	NetworkPassphrase string `json:"network_passphrase"`
}

var documentHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// createInvoiceParams holds the validated contract arguments derived from a
// createInvoiceRequest plus the authenticated issuer.
type createInvoiceParams struct {
	Issuer       string
	Buyer        string
	FaceValue    *big.Int
	DueDate      uint64
	FundingAsset string
	MemoHash     string
	DocumentHash string
}

// HandleCreateInvoice serves POST /invoices (protected). It validates the
// request and returns an unsigned, simulated create transaction for the
// authenticated issuer to sign. It never signs on behalf of the issuer and
// never submits the transaction.
func (h *APIHandler) HandleCreateInvoice(w http.ResponseWriter, r *http.Request) {
	var body createInvoiceRequest
	if !decodeJSONBody(w, r, &body, maxCreateInvoiceBodyBytes) {
		return
	}

	if _, ok := GetUserAddress(r.Context()); !ok {
		// Let validateCreateInvoiceRequest return the standard 401 before any
		// funding-asset resolution runs, so bad server config or an invalid
		// asset cannot mask a missing authenticated issuer.
		_, err := validateCreateInvoiceRequest(r.Context(), body, "")
		writeHTTPError(w, r, err)
		return
	}

	fundingAsset, err := h.resolveFundingAsset(body)
	if err != nil {
		var he *httpError
		if errors.As(err, &he) {
			writeHTTPError(w, r, err)
		} else {
			internalError(w, r, "failed to resolve funding asset", err)
		}
		return
	}

	params, err := validateCreateInvoiceRequest(r.Context(), body, fundingAsset)
	if err != nil {
		writeHTTPError(w, r, err)
		return
	}

	txXDR, invoiceID, err := h.prepareCreateInvoiceTx(r.Context(), params)
	if err != nil {
		writeHTTPError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, preparedInvoiceResponse{
		InvoiceID:         invoiceID,
		Transaction:       txXDR,
		NetworkPassphrase: h.cfg.NetworkPassphrase,
	})
}

// HandleSubmitInvoice serves POST /invoices/submit (protected). It accepts a
// transaction the issuer's wallet signed, checks that it is a create call for
// the authenticated issuer on the configured invoice contract, submits it
// unchanged, waits for confirmation, and stores the document hash carried in
// the transaction memo.
func (h *APIHandler) HandleSubmitInvoice(w http.ResponseWriter, r *http.Request) {
	var body submitInvoiceRequest
	if !decodeJSONBody(w, r, &body, maxSubmitInvoiceBodyBytes) {
		return
	}

	issuer, ok := GetUserAddress(r.Context())
	if !ok || issuer == "" {
		writeHTTPError(w, r, httpErrorf(http.StatusUnauthorized, "Unauthorized: user address missing from context"))
		return
	}
	if body.Transaction == "" {
		writeHTTPError(w, r, httpErrorf(http.StatusBadRequest, "missing transaction"))
		return
	}

	documentHash, err := validateCreateInvoiceSubmission(body.Transaction, h.cfg.InvoiceContractID, issuer)
	if err != nil {
		writeHTTPError(w, r, err)
		return
	}
	if submitResp.Status == "ERROR" {
		if isSequenceError(submitResp.Error) {
			writeHTTPError(w, r, httpErrorf(http.StatusConflict, "transaction rejected due to a sequence conflict; please retry"))
			return
		}
		writeHTTPError(w, r, httpErrorf(http.StatusBadRequest, "transaction submission rejected: %s", submitResp.Error))
		return
	}

	submitResp, err := h.sendTransaction(r.Context(), body.Transaction)
	if err != nil {
		writeHTTPError(w, r, err)
		return
	}
	if submitResp.Status == "ERROR" {
		if isSequenceError(submitResp.Error) {
			writeHTTPError(w, r, httpErrorf(http.StatusConflict, "transaction rejected due to a sequence conflict; please retry"))
			return
		}
		writeHTTPError(w, r, httpErrorf(http.StatusBadRequest, "transaction submission rejected: %s", submitResp.Error))
		return
	}

	status, invoiceID, err := h.awaitTransaction(r.Context(), submitResp.Hash)
	if err != nil {
		writeHTTPError(w, r, err)
		return
	}
	if status == "FAILED" {
		writeErrorResponse(w, r, http.StatusUnprocessableEntity, "INVOICE_CREATE_FAILED", "transaction failed on-chain", nil)
		return
	}
	if documentHash != "" {
		if err := h.storeInvoiceDocumentHashFn(r.Context(), invoiceID, documentHash); err != nil {
			internalError(w, r, "failed to store invoice document hash", err)
			return
		}
	}

	responseStatus := http.StatusCreated
	if status == "PENDING" {
		responseStatus = http.StatusAccepted
	}
	writeJSON(w, responseStatus, map[string]string{
		"invoice_id":       invoiceID,
		"transaction_hash": submitResp.Hash,
		"status":           status,
	})
}

// validateCreateInvoiceSubmission checks that a signed transaction is a single
// create invocation on contractID whose source account and issuer argument are
// the authenticated issuer. It returns the document hash carried in the
// transaction memo, if one is present.
func validateCreateInvoiceSubmission(txXDR, contractID, issuer string) (string, error) {
	genericTx, err := txnbuild.TransactionFromXDR(txXDR)
	if err != nil {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: must be a base64 transaction envelope")
	}
	tx, ok := genericTx.Transaction()
	if !ok {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: must be a regular transaction envelope")
	}
	if len(tx.Signatures()) == 0 {
		return "", httpErrorf(http.StatusBadRequest, "transaction is not signed")
	}
	if tx.SourceAccount().AccountID != issuer {
		return "", httpErrorf(http.StatusForbidden, "transaction source does not match authenticated issuer")
	}

	ops := tx.Operations()
	if len(ops) != 1 {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: expected exactly one operation")
	}
	invoke, ok := ops[0].(*txnbuild.InvokeHostFunction)
	if !ok {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: expected an invoke host function operation")
	}
	if invoke.SourceAccount != "" && invoke.SourceAccount != issuer {
		return "", httpErrorf(http.StatusForbidden, "operation source does not match authenticated issuer")
	}
	invokeContract := invoke.HostFunction.InvokeContract
	if invoke.HostFunction.Type != xdr.HostFunctionTypeHostFunctionTypeInvokeContract || invokeContract == nil {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: expected an invoke contract operation")
	}
	if invokeContract.ContractAddress.ContractId == nil {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: missing contract address")
	}
	gotContract, err := strkey.Encode(strkey.VersionByteContract, invokeContract.ContractAddress.ContractId[:])
	if err != nil || gotContract != contractID {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: unexpected contract")
	}
	if string(invokeContract.FunctionName) != "create" {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: expected create invocation")
	}
	if len(invokeContract.Args) == 0 || invokeContract.Args[0].Type != xdr.ScValTypeScvAddress ||
		invokeContract.Args[0].Address == nil || invokeContract.Args[0].Address.AccountId == nil ||
		invokeContract.Args[0].Address.AccountId.Ed25519 == nil {
		return "", httpErrorf(http.StatusBadRequest, "invalid transaction: missing issuer argument")
	}
	gotIssuer, err := strkey.Encode(strkey.VersionByteAccountID, invokeContract.Args[0].Address.AccountId.Ed25519[:])
	if err != nil || gotIssuer != issuer {
		return "", httpErrorf(http.StatusForbidden, "invoice issuer does not match authenticated issuer")
	}

	documentHash := ""
	if memo, ok := tx.Memo().(txnbuild.MemoHash); ok {
		documentHash = hex.EncodeToString(memo[:])
	}
	return documentHash, nil
}

// validateCreateInvoiceRequest checks that the caller is authenticated and that
// the request body carries a well-formed buyer address, a positive face value
// within the u128 range, a due date inside the accepted window, a valid funding
// asset contract ID (or uses defaultFundingAsset when omitted), and an optional
// 32-byte memo hash. It performs no I/O, so it is unit-testable on its own.
func validateCreateInvoiceRequest(ctx context.Context, body createInvoiceRequest, defaultFundingAsset string) (*createInvoiceParams, error) {
	issuer, ok := GetUserAddress(ctx)
	if !ok || issuer == "" {
		return nil, httpErrorf(http.StatusUnauthorized, "Unauthorized: user address missing from context")
	}

	if body.Buyer == "" || body.FaceValue == "" || body.DueDate <= 0 {
		return nil, httpErrorf(http.StatusBadRequest, "missing required invoice parameters")
	}
	if body.DocumentHash != "" && !documentHashPattern.MatchString(body.DocumentHash) {
		return nil, httpErrorf(http.StatusBadRequest, "invalid document_hash: must be 64 lowercase hexadecimal characters without a 0x prefix")
	}
	if body.MemoHash != "" && !documentHashPattern.MatchString(body.MemoHash) {
		return nil, httpErrorf(http.StatusBadRequest, "invalid memo_hash: must be 64 lowercase hexadecimal characters without a 0x prefix")
	}

	if _, err := keypair.Parse(body.Buyer); err != nil {
		return nil, httpErrorf(http.StatusBadRequest, "invalid buyer address")
	}

	fundingAsset := body.FundingAsset
	if fundingAsset == "" {
		fundingAsset = defaultFundingAsset
	}
	if !isValidAssetContractID(fundingAsset) {
		return nil, httpErrorf(http.StatusBadRequest, "invalid funding_asset: must be a Stellar asset contract ID (C...)")
	}

	// Reject absurdly long decimal strings before parsing so a huge request
	// cannot trigger needless big.Int work; the u128 range needs at most 39
	// digits, so anything beyond maxFaceValueDigits cannot be valid.
	if len(body.FaceValue) > maxFaceValueDigits {
		return nil, httpErrorf(http.StatusBadRequest, "invalid face value: face_value exceeds the u128 range (max 2^128 - 1)")
	}

	faceValueBig, ok := new(big.Int).SetString(body.FaceValue, 10)
	if !ok || faceValueBig.Sign() <= 0 {
		return nil, httpErrorf(http.StatusBadRequest, "invalid face value")
	}
	if faceValueBig.BitLen() > 128 {
		return nil, httpErrorf(http.StatusBadRequest, "invalid face value: face_value exceeds the u128 range (max 2^128 - 1)")
	}

	dueDate, err := validateDueDate(body.DueDate)
	if err != nil {
		return nil, err
	}

	return &createInvoiceParams{
		Issuer:       issuer,
		Buyer:        body.Buyer,
		FaceValue:    faceValueBig,
		DueDate:      dueDate,
		FundingAsset: fundingAsset,
		MemoHash:     body.MemoHash,
		DocumentHash: body.DocumentHash,
	}, nil
}

// resolveFundingAsset turns the request's asset field into a funding-asset
// contract ID. It accepts either the web form's asset symbol (USDC or XLM) or
// an explicit funding_asset contract ID, and defaults an omitted field to the
// configured USDC SAC.
func (h *APIHandler) resolveFundingAsset(body createInvoiceRequest) (string, error) {
	if body.Asset != "" && body.FundingAsset != "" {
		return "", httpErrorf(http.StatusBadRequest, "invalid asset: specify either asset or funding_asset, not both")
	}
	if body.Asset != "" {
		return h.fundingAssetForSymbol(body.Asset)
	}
	if body.FundingAsset != "" {
		return body.FundingAsset, nil
	}
	return h.defaultUSDCAssetContractID()
}

// fundingAssetForSymbol maps an asset symbol to its Stellar Asset Contract ID.
// Unknown symbols return a clear 400 instead of reaching the contract call.
func (h *APIHandler) fundingAssetForSymbol(symbol string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(symbol)) {
	case "USDC":
		return h.defaultUSDCAssetContractID()
	case "XLM":
		contractID, err := xdr.MustNewNativeAsset().ContractID(h.cfg.NetworkPassphrase)
		if err != nil {
			return "", err
		}
		return strkey.Encode(strkey.VersionByteContract, contractID[:])
	default:
		return "", httpErrorf(http.StatusBadRequest, "invalid asset: unsupported asset %q (supported: USDC, XLM)", symbol)
	}
}

// defaultUSDCAssetContractID derives the Stellar Asset Contract ID for the
// configured USDC asset on the configured network. POST /invoices uses it when
// the request omits both asset and funding_asset.
func (h *APIHandler) defaultUSDCAssetContractID() (string, error) {
	asset, err := xdr.NewCreditAsset(h.cfg.USDCAssetCode, h.cfg.USDCIssuer)
	if err != nil {
		return "", err
	}
	contractID, err := asset.ContractID(h.cfg.NetworkPassphrase)
	if err != nil {
		return "", err
	}
	return strkey.Encode(strkey.VersionByteContract, contractID[:])
}

// validateDueDate ensures due_date is a future timestamp below the maximum
// horizon. Timestamps in the past or beyond maxDueDateHorizonSeconds are
// rejected before the server spends fees simulating and submitting the
// transaction.
func validateDueDate(dueDate int64) (uint64, error) {
	now := time.Now().Unix()
	if dueDate <= now {
		return 0, httpErrorf(http.StatusBadRequest, "invalid due date: due_date must be a future Unix timestamp")
	}
	if dueDate > now+maxDueDateHorizonSeconds {
		return 0, httpErrorf(http.StatusBadRequest, "invalid due date: due_date exceeds the maximum horizon of %d days from now", maxDueDateHorizonSeconds/(24*60*60))
	}
	return uint64(dueDate), nil
}

// prepareCreateInvoiceTx builds a create-invoice transaction with the issuer as
// its source account, simulates it, attaches the simulated Soroban data, fee
// and auth entries, and returns the unsigned envelope. The issuer's wallet
// signs the envelope; the server never signs it.
func (h *APIHandler) prepareCreateInvoiceTx(ctx context.Context, params *createInvoiceParams) (txXDR string, invoiceID string, err error) {
	op, err := buildCreateInvoiceOp(h.cfg.InvoiceContractID, params)
	if err != nil {
		return "", "", err
	}

	seq, err := h.fetchAccountSequence(ctx, params.Issuer)
	if err != nil {
		return "", "", err
	}

	txParams := txnbuild.TransactionParams{
		SourceAccount: &txnbuild.SimpleAccount{
			AccountID: params.Issuer,
			Sequence:  seq,
		},
		IncrementSequenceNum: true,
		BaseFee:              txnbuild.MinBaseFee,
		Preconditions: txnbuild.Preconditions{
			TimeBounds: txnbuild.NewTimebounds(0, time.Now().Add(1*time.Hour).Unix()),
		},
		Operations: []txnbuild.Operation{op},
	}
	if params.DocumentHash != "" {
		raw, decodeErr := hex.DecodeString(params.DocumentHash)
		if decodeErr != nil || len(raw) != 32 {
			return "", "", httpErrorf(http.StatusBadRequest, "invalid document_hash: must be 32 bytes of lowercase hexadecimal")
		}
		var memo txnbuild.MemoHash
		copy(memo[:], raw)
		txParams.Memo = memo
	}

	tx, err := txnbuild.NewTransaction(txParams)
	if err != nil {
		return "", "", httpErrorf(http.StatusInternalServerError, "failed to construct transaction")
	}

	txBase64, err := tx.Base64()
	if err != nil {
		return "", "", httpErrorf(http.StatusInternalServerError, "failed to encode transaction to base64")
	}

	simResp, invoiceID, err := h.simulateCreateInvoiceTx(ctx, txBase64)
	if err != nil {
		return "", "", err
	}

	preparedXDR, err := h.signCreateInvoiceTx(ctx, tx, txBase64, simResp)
	if err != nil {
		return "", "", err
	}
	return preparedXDR, invoiceID, nil
}

// fetchAccountSequence reads the current sequence number of address from
// Soroban RPC.
func (h *APIHandler) fetchAccountSequence(ctx context.Context, address string) (int64, error) {
	var accResp soroban.GetAccountResponse
	if err := soroban.CallSorobanRPC(ctx, h.cfg.SorobanRPCURL, "getAccount", map[string]string{"address": address}, &accResp); err != nil {
		// err may embed the full RPC URL (and any API key in it); log it and
		// return a client-safe message instead of interpolating it (issue #921).
		slog.ErrorContext(ctx, "failed to fetch issuer account", "error", err)
		return 0, httpErrorf(http.StatusInternalServerError, "failed to fetch issuer account")
	}

	seq, err := strconv.ParseInt(accResp.Sequence, 10, 64)
	if err != nil {
		return 0, httpErrorf(http.StatusInternalServerError, "failed to parse sequence number")
	}
	return seq, nil
}

// buildCreateInvoiceOp converts the validated params into the invoice
// contract's `create` invocation.
func buildCreateInvoiceOp(contractID string, params *createInvoiceParams) (*txnbuild.InvokeHostFunction, error) {
	issuerVal, err := soroban.MakeAddressScVal(params.Issuer)
	if err != nil {
		return nil, httpErrorf(http.StatusInternalServerError, "failed to build issuer address")
	}
	buyerVal, err := soroban.MakeAddressScVal(params.Buyer)
	if err != nil {
		return nil, httpErrorf(http.StatusInternalServerError, "failed to build buyer address")
	}
	// Validation guarantees face value fits a u128, so a failure here would
	// indicate a programming error rather than bad client input.
	faceValueVal, err := soroban.MakeU128ScVal(params.FaceValue)
	if err != nil {
		return nil, httpErrorf(http.StatusBadRequest, "invalid face value: %s", err.Error())
	}
	dueDateVal := soroban.MakeU64ScVal(params.DueDate)
	fundingAssetVal, err := soroban.MakeAddressScVal(params.FundingAsset)
	if err != nil {
		return nil, httpErrorf(http.StatusInternalServerError, "failed to build funding asset address")
	}
	memoHashVal, err := makeMemoHashScVal(params.MemoHash)
	if err != nil {
		return nil, httpErrorf(http.StatusBadRequest, "invalid memo_hash: %s", err.Error())
	}

	op, err := soroban.BuildInvokeContractOp(contractID, "create", []xdr.ScVal{issuerVal, buyerVal, faceValueVal, dueDateVal, fundingAssetVal, memoHashVal})
	if err != nil {
		return nil, httpErrorf(http.StatusInternalServerError, "failed to build contract operation")
	}
	return op, nil
}

// makeMemoHashScVal turns an optional 64-character hex memo hash into the
// contract's Option<BytesN<32>> argument: ScVal::Void when absent, and a
// 32-byte ScVal::Bytes value when present.
func makeMemoHashScVal(memoHash string) (xdr.ScVal, error) {
	if memoHash == "" {
		return xdr.ScVal{Type: xdr.ScValTypeScvVoid}, nil
	}
	memoBytes, err := hex.DecodeString(memoHash)
	if err != nil || len(memoBytes) != 32 {
		return xdr.ScVal{}, fmt.Errorf("memo_hash must be 32 bytes of lowercase hexadecimal")
	}
	scBytes := xdr.ScBytes(memoBytes)
	return xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &scBytes}, nil
}

// simulateCreateInvoiceTx simulates txBase64 and returns the simulation
// response together with the invoice ID the contract would generate.
func (h *APIHandler) simulateCreateInvoiceTx(ctx context.Context, txBase64 string) (*soroban.SimulateResponse, string, error) {
	var simResp soroban.SimulateResponse
	if err := soroban.CallSorobanRPC(ctx, h.cfg.SorobanRPCURL, "simulateTransaction", map[string]string{"transaction": txBase64}, &simResp); err != nil {
		// err may embed the full RPC URL (and any API key in it); log it and
		// return a client-safe message instead of interpolating it (issue #921).
		slog.ErrorContext(ctx, "invoice simulation failed", "error", err)
		return nil, "", httpErrorf(http.StatusInternalServerError, "simulation failed")
	}

	if len(simResp.Results) == 0 {
		return nil, "", httpErrorf(http.StatusInternalServerError, "simulation did not yield a result")
	}

	invoiceID, err := soroban.ParseInvoiceIDFromResult(simResp.Results[0].Xdr)
	if err != nil {
		return nil, "", httpErrorf(http.StatusInternalServerError, "failed to parse generated invoice id: %s", err.Error())
	}

	return &simResp, invoiceID, nil
}

// signCreateInvoiceTx grafts the simulated Soroban transaction data, resource
// fee and auth entries onto the envelope. It deliberately does not sign the
// transaction, so the issuer's wallet is the only signer.
func (h *APIHandler) signCreateInvoiceTx(ctx context.Context, tx *txnbuild.Transaction, txBase64 string, simResp *soroban.SimulateResponse) (string, error) {
	// Read and modify the envelope for Soroban Data and Fee
	var env xdr.TransactionEnvelope
	if err := xdr.SafeUnmarshalBase64(txBase64, &env); err != nil {
		return "", httpErrorf(http.StatusInternalServerError, "failed to unmarshal tx envelope")
	}
	if env.V1 == nil || len(env.V1.Tx.Operations) != 1 || env.V1.Tx.Operations[0].Body.InvokeHostFunctionOp == nil {
		return "", httpErrorf(http.StatusInternalServerError, "invalid transaction envelope")
	}

	var txData xdr.SorobanTransactionData
	if err := xdr.SafeUnmarshalBase64(simResp.TransactionData, &txData); err != nil {
		return "", httpErrorf(http.StatusInternalServerError, "failed to unmarshal simulation transaction data")
	}

	env.V1.Tx.Ext.V = 1
	env.V1.Tx.Ext.SorobanData = &txData

	resFee, err := strconv.ParseInt(simResp.MinResourceFee, 10, 64)
	if err != nil {
		return "", httpErrorf(http.StatusInternalServerError, "failed to parse resource fee")
	}
	fee, err := calculateCreateInvoiceFee(tx.BaseFee(), resFee, h.cfg.InvoiceFeeMarginBps)
	if err != nil {
		slog.ErrorContext(ctx, "failed to calculate invoice transaction fee", "error", err)
		return "", httpErrorf(http.StatusInternalServerError, "failed to calculate transaction fee")
	}
	env.V1.Tx.Fee = fee

	invokeOp := env.V1.Tx.Operations[0].Body.InvokeHostFunctionOp
	for _, authXDR := range simResp.Auth {
		var entry xdr.SorobanAuthorizationEntry
		if err := xdr.SafeUnmarshalBase64(authXDR, &entry); err != nil {
			return "", httpErrorf(http.StatusInternalServerError, "failed to unmarshal simulation auth entry")
		}
		invokeOp.Auth = append(invokeOp.Auth, entry)
	}

	envBytes, err := env.MarshalBinary()
	if err != nil {
		return "", httpErrorf(http.StatusInternalServerError, "failed to marshal prepared envelope")
	}
	return base64.StdEncoding.EncodeToString(envBytes), nil
}

// calculateCreateInvoiceFee applies the configured fee margin to the base fee
// plus simulated resource fee, rounding up, and rejects values that cannot fit
// in the transaction envelope's uint32 fee field.
func calculateCreateInvoiceFee(baseFee, resourceFee int64, marginBps int) (xdr.Uint32, error) {
	if baseFee < 0 || resourceFee < 0 {
		return 0, httpErrorf(http.StatusInternalServerError, "transaction fees must be non-negative")
	}
	if marginBps < 0 || marginBps > 10000 {
		return 0, httpErrorf(http.StatusInternalServerError, "invoice fee margin must be between 0 and 10000 bps")
	}

	basePlusResource := new(big.Int).Add(big.NewInt(baseFee), big.NewInt(resourceFee))
	feeWithMargin := new(big.Int).Mul(basePlusResource, big.NewInt(int64(10000+marginBps)))
	feeWithMargin.Add(feeWithMargin, big.NewInt(9999))
	feeWithMargin.Quo(feeWithMargin, big.NewInt(10000))

	maxFee := new(big.Int).SetUint64(uint64(math.MaxUint32))
	if feeWithMargin.Cmp(maxFee) > 0 {
		return 0, httpErrorf(http.StatusInternalServerError, "calculated transaction fee exceeds uint32 range")
	}
	return xdr.Uint32(feeWithMargin.Uint64()), nil
}

// submitTransactionResponse is the subset of the sendTransaction result the
// indexer uses.
type submitTransactionResponse struct {
	Hash   string `json:"hash"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

// isSequenceError reports whether a sendTransaction error string indicates the
// transaction was rejected because of its sequence number. Soroban RPC reports
// these as tx_bad_seq, sometimes with other separators or casing.
func isSequenceError(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "bad_seq") ||
		strings.Contains(lower, "bad seq") ||
		strings.Contains(lower, "badseq")
}

// sendTransaction submits signedTx to the network without waiting for the
// transaction to be confirmed.
func (h *APIHandler) sendTransaction(ctx context.Context, signedTx string) (*submitTransactionResponse, error) {
	var resp submitTransactionResponse
	if err := soroban.CallSorobanRPC(ctx, h.cfg.SorobanRPCURL, "sendTransaction", map[string]string{"transaction": signedTx}, &resp); err != nil {
		// err may embed the full RPC URL (and any API key in it); log it and
		// return a client-safe message instead of interpolating it (issue #921).
		slog.ErrorContext(ctx, "failed to send transaction", "error", err)
		return nil, httpErrorf(http.StatusInternalServerError, "failed to send transaction")
	}
	return &resp, nil
}

// awaitTransaction polls getTransaction for hash until it succeeds, fails, or
// the polling budget or request context runs out. Exhausting the attempt budget
// returns PENDING so the handler can answer 202 with the submitted hash; a
// request cancellation remains an error.
func (h *APIHandler) awaitTransaction(ctx context.Context, hash string) (string, string, error) {
	type getTransactionResult struct {
		Hash          string `json:"hash"`
		Status        string `json:"status"`
		Error         string `json:"error"`
		ResultXdr     string `json:"resultXdr"`
		ResultMetaXdr string `json:"resultMetaXdr"`
	}

	var txResult getTransactionResult
	pollAttempts := 0

	for {
		if err := soroban.CallSorobanRPC(ctx, h.cfg.SorobanRPCURL, "getTransaction", map[string]string{"hash": hash}, &txResult); err != nil {
			// err may embed the full RPC URL (and any API key in it); log it and
			// return a client-safe message instead of interpolating it (issue #921).
			slog.ErrorContext(ctx, "failed to poll transaction", "error", err)
			return "", "", httpErrorf(http.StatusInternalServerError, "failed to poll transaction")
		}

		if txResult.Status == "SUCCESS" {
			invoiceID, err := parseInvoiceIDFromMeta(txResult.ResultMetaXdr)
			if err != nil {
				slog.ErrorContext(ctx, "failed to parse invoice id from transaction metadata", "error", err)
				return "", "", httpErrorf(http.StatusInternalServerError, "failed to parse invoice id from transaction result")
			}
			return txResult.Status, invoiceID, nil
		}

		if txResult.Status == "FAILED" {
			slog.ErrorContext(ctx, "transaction failed on-chain",
				"hash", hash,
				"error", txResult.Error,
				"decoded_result", describeTransactionFailure(txResult.ResultXdr),
			)
			return "FAILED", "", nil
		}

		pollAttempts++
		if pollAttempts >= maxPollAttempts {
			return "PENDING", "", nil
		}

		select {
		case <-ctx.Done():
			return "", "", httpErrorf(http.StatusGatewayTimeout, "request cancelled: %s", ctx.Err().Error())
		case <-time.After(createInvoicePollDelay):
		}
	}
}

// parseInvoiceIDFromMeta extracts the create call's BytesN<32> return value
// from a base64 getTransaction resultMetaXdr.
func parseInvoiceIDFromMeta(metaXDR string) (string, error) {
	if metaXDR == "" {
		return "", errors.New("missing transaction metadata")
	}
	var meta xdr.TransactionMeta
	if err := xdr.SafeUnmarshalBase64(metaXDR, &meta); err != nil {
		return "", err
	}
	var val *xdr.ScVal
	switch {
	case meta.V3 != nil && meta.V3.SorobanMeta != nil:
		returnValue := meta.V3.SorobanMeta.ReturnValue
		val = &returnValue
	case meta.V4 != nil && meta.V4.SorobanMeta != nil:
		val = meta.V4.SorobanMeta.ReturnValue
	}
	if val == nil || val.Bytes == nil {
		return "", errors.New("transaction metadata has no return value")
	}
	return hex.EncodeToString(*val.Bytes), nil
}

// describeTransactionFailure extracts transaction, operation and invoke result
// codes from resultXdr for server-side logs only; its output is never returned
// to API clients.
func describeTransactionFailure(resultXDR string) string {
	if strings.TrimSpace(resultXDR) == "" {
		return "no resultXdr returned"
	}

	var result xdr.TransactionResult
	if err := xdr.SafeUnmarshalBase64(resultXDR, &result); err != nil {
		return "undecodable resultXdr: " + err.Error()
	}

	details := []string{"transaction=" + result.Result.Code.String()}
	if result.Result.Results != nil {
		for i, op := range *result.Result.Results {
			detail := "op[" + strconv.Itoa(i) + "]=" + op.Code.String()
			if tr, ok := op.GetTr(); ok {
				detail += " type=" + tr.Type.String()
				if invoke, ok := tr.GetInvokeHostFunctionResult(); ok {
					detail += " invoke=" + invoke.Code.String()
				}
			}
			details = append(details, detail)
		}
	}
	return strings.Join(details, ", ")
}
