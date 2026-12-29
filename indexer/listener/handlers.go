package listener

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"trusttrove/indexer/api"
	"trusttrove/indexer/config"
	"trusttrove/indexer/db"
	"trusttrove/indexer/soroban"
	"trusttrove/indexer/xdrutil"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

var errPermanentEvent = errors.New("permanent event")

func permanentEvent(err error) error {
	return fmt.Errorf("%w: %w", errPermanentEvent, err)
}

// SyncPoolStats retrieves latest pool statistics from the contract on-chain and updates the database
func SyncPoolStats(ctx context.Context, cfg *config.Config, serverKP *keypair.Full) error {
	slog.Info("Syncing pool stats from chain...")

	// Read stats from pool contract on-chain
	scValResult, err := soroban.ReadContract(ctx, cfg.SorobanRPCURL, cfg.PoolContractID, "get_stats", []xdr.ScVal{}, serverKP)
	if err != nil {
		return fmt.Errorf("sync pool stats: read contract: %w", err)
	}

	totalDeposits := "0"
	totalFunded := "0"
	availableLiquidity := "0"
	utilizationRateBps := 0
	totalYieldDistributed := "0"
	activeInvoiceCount := 0
	totalShares := "0"

	if val, ok := xdrutil.GetMapVal(scValResult, "total_deposits"); ok {
		totalDeposits = xdrutil.ParseU128(val)
	}
	if val, ok := xdrutil.GetMapVal(scValResult, "total_funded"); ok {
		totalFunded = xdrutil.ParseU128(val)
	}
	if val, ok := xdrutil.GetMapVal(scValResult, "available_liquidity"); ok {
		availableLiquidity = xdrutil.ParseU128(val)
	}
	if val, ok := xdrutil.GetMapVal(scValResult, "utilization_rate_bps"); ok {
		utilizationRateBps = int(xdrutil.ParseU32(val))
	}
	if val, ok := xdrutil.GetMapVal(scValResult, "total_yield_distributed"); ok {
		totalYieldDistributed = xdrutil.ParseU128(val)
	}
	if val, ok := xdrutil.GetMapVal(scValResult, "active_invoice_count"); ok {
		activeInvoiceCount = int(xdrutil.ParseU32(val))
	}
	if val, ok := xdrutil.GetMapVal(scValResult, "total_shares"); ok {
		totalShares = xdrutil.ParseU128(val)
	}

	dbStats := &db.DbPoolStats{
		TotalDeposits:         totalDeposits,
		TotalFunded:           totalFunded,
		AvailableLiquidity:    availableLiquidity,
		UtilizationRateBps:    utilizationRateBps,
		TotalYieldDistributed: totalYieldDistributed,
		ActiveInvoiceCount:    activeInvoiceCount,
		TotalShares:           totalShares,
	}

	err = db.UpdatePoolStats(ctx, dbStats)
	if err != nil {
		return fmt.Errorf("sync pool stats: database update: %w", err)
	}

	slog.Info("Pool stats successfully synced", "deposits", totalDeposits, "funded", totalFunded)
	return nil
}

// poolStatsSyncTimeout bounds the coalesced SyncPoolStats call. The RPC read
// can otherwise retry for far longer than a poll interval, stalling the
// listener's event loop.
const poolStatsSyncTimeout = 10 * time.Second

// markPoolStatsDirty records that an indexed event changed pool state. The
// actual SyncPoolStats call is deferred to the end of the poll cycle, so a
// batch of N funded/repaid/defaulted events costs one RPC round trip instead
// of N (issue #943). The event id is kept only for the warning logged if that
// single sync fails.
func (l *EventListener) markPoolStatsDirty(eventID string) {
	l.poolStatsDirty = true
	if eventID != "" {
		l.poolStatsPendingEvents = append(l.poolStatsPendingEvents, eventID)
	}
}

// flushPoolStats runs the deferred SyncPoolStats once per poll cycle. A
// failure is logged instead of returned: the events themselves were already
// indexed, so a transient chain/DB error here must not cause them to be
// retried or dropped, and the next poll retries the sync.
func (l *EventListener) flushPoolStats(ctx context.Context) {
	if !l.poolStatsDirty {
		return
	}
	l.poolStatsDirty = false
	events := l.poolStatsPendingEvents
	l.poolStatsPendingEvents = nil

	if ctx.Err() != nil {
		// The listener is stopping; leave the flag clean for the next poll
		// after a restart rather than delaying shutdown with a sync.
		return
	}

	syncCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		poolStatsSyncTimeout,
	)
	defer cancel()

	if err := l.syncPoolStatsFn(syncCtx); err != nil {
		slog.Warn("pool stats sync failed", "eventIds", events, "error", err)
	}
}

// Event-specific handlers called by the listener loop

func (l *EventListener) handleInvoiceCreated(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64) error {
	var val xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Value, &val)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse value: %w", err))
	}

	// Parse invoice struct/map fields
	id := ""
	issuer := ""
	buyer := ""
	faceValue := "0"
	dueDate := int64(0)

	if idVal, ok := xdrutil.GetMapVal(val, "id"); ok {
		id = xdrutil.ParseBytes(idVal)
	}
	if issuerVal, ok := xdrutil.GetMapVal(val, "issuer"); ok {
		issuer = xdrutil.ParseAddress(issuerVal)
	}
	if buyerVal, ok := xdrutil.GetMapVal(val, "buyer"); ok {
		buyer = xdrutil.ParseAddress(buyerVal)
	}
	if faceVal, ok := xdrutil.GetMapVal(val, "face_value"); ok {
		faceValue = xdrutil.ParseU128(faceVal)
	}
	if dueVal, ok := xdrutil.GetMapVal(val, "due_date"); ok {
		dueDate = xdrutil.ParseU64(dueVal)
	}

	if id == "" || issuer == "" || buyer == "" {
		return permanentEvent(fmt.Errorf("event value missing required invoice fields: id=%s, issuer=%s, buyer=%s", id, issuer, buyer))
	}
	if err := db.ValidateInvoiceAmounts(faceValue, "0"); err != nil {
		return permanentEvent(fmt.Errorf("invalid invoice amounts: %w", err))
	}

	dbInvoice := &db.DbInvoice{
		ID:              id,
		Issuer:          issuer,
		Buyer:           buyer,
		FaceValue:       faceValue,
		DiscountBps:     0,
		FundedAmount:    "0",
		DueDate:         dueDate,
		Status:          "Created",
		CreatedAt:       ledgerClosedAt,
		IssuerConfirmed: false,
		BuyerConfirmed:  false,
	}

	inserted, err := db.InsertInvoice(ctx, tx, dbInvoice)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return permanentEvent(err)
		}
		return err
	}

	if inserted {
		slog.Info("Indexed event: InvoiceCreated", "id", id, "issuer", issuer, "faceValue", faceValue)
	} else {
		slog.Info("InvoiceCreated already indexed", "id", id)
	}
	return nil
}

func (l *EventListener) handleInvoiceListed(ctx context.Context, tx db.Querier, event SorobanEvent) error {
	// Topic format: ["InvoiceListed" / "list_for_financing", invoice_id_bytes]
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for list event"))
	}

	var idVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("list event topic invoice_id is not bytes"))
	}

	var val xdr.ScVal
	err = xdr.SafeUnmarshalBase64(event.Value, &val)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse value: %w", err))
	}
	discountBps := int(xdrutil.ParseU32(val))

	err = db.UpdateInvoiceListed(ctx, tx, invoiceID, "Listed", discountBps)
	if err != nil {
		return err
	}

	slog.Info("Indexed event: InvoiceListed", "id", invoiceID, "discountBps", discountBps)
	return nil
}

func (l *EventListener) handleInvoiceFunded(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64) error {
	// Topic format: ["InvoiceFunded" / "fund_invoice", invoice_id_bytes]
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for funded event"))
	}

	var idVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("funded event topic invoice_id is not bytes"))
	}

	var val xdr.ScVal
	err = xdr.SafeUnmarshalBase64(event.Value, &val)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse value: %w", err))
	}
	fundedAmount := xdrutil.ParseU128(val)

	err = db.UpdateInvoiceFunded(ctx, tx, invoiceID, "Funded", fundedAmount, ledgerClosedAt)
	if err != nil {
		return err
	}

	slog.Info("Indexed event: InvoiceFunded", "id", invoiceID, "fundedAmount", fundedAmount)

	// Pool state changed; one coalesced stats sync runs at the end of the poll.
	l.markPoolStatsDirty(event.ID)
	return nil
}

func (l *EventListener) handleInvoiceShipped(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for shipped event"))
	}

	var idVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("shipped event topic invoice_id is not bytes"))
	}

	err = db.UpdateInvoiceShipped(ctx, tx, invoiceID, "Active", ledgerClosedAt)
	if err != nil {
		return err
	}

	slog.Info("Indexed event: InvoiceShipped", "id", invoiceID)
	return nil
}

func (l *EventListener) handleDeliveryConfirmed(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for confirmed event"))
	}

	var idVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("confirmed event topic invoice_id is not bytes"))
	}

	err = db.UpdateInvoiceDeliveryConfirmed(ctx, tx, invoiceID, "Confirmed", ledgerClosedAt)
	if err != nil {
		return err
	}

	slog.Info("Indexed event: DeliveryConfirmed", "id", invoiceID)
	return nil
}

func (l *EventListener) handleInvoiceRepaid(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for repaid event"))
	}

	var idVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("repaid event topic invoice_id is not bytes"))
	}

	err = db.UpdateInvoiceRepaid(ctx, tx, invoiceID, "Repaid", ledgerClosedAt)
	if err != nil {
		return err
	}

	slog.Info("Indexed event: InvoiceRepaid", "id", invoiceID)

	// Pool state changed; one coalesced stats sync runs at the end of the poll.
	l.markPoolStatsDirty(event.ID)
	return nil
}

func (l *EventListener) handleInvoiceDefaulted(ctx context.Context, tx db.Querier, event SorobanEvent) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for default event"))
	}

	var idVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("default event topic invoice_id is not bytes"))
	}

	err = db.UpdateInvoiceStatus(ctx, tx, invoiceID, "Defaulted")
	if err != nil {
		return err
	}

	slog.Info("Indexed event: InvoiceDefaulted", "id", invoiceID)

	// Pool state changed; one coalesced stats sync runs at the end of the poll.
	l.markPoolStatsDirty(event.ID)
	return nil
}

func (l *EventListener) handleAttestationSubmitted(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64) error {
	// Topic format: ["AttestationSubmitted" / "submit_attestation", invoice_id_bytes, agent_id_symbol]
	// Value: risk_score (u32)
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for attestation event"))
	}

	var idVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("attestation event topic invoice_id is not bytes"))
	}

	// Parse agent_id from topic[2] if present
	agentID := ""
	if len(event.Topic) >= 3 {
		var agentVal xdr.ScVal
		if err := xdr.SafeUnmarshalBase64(event.Topic[2], &agentVal); err != nil {
			return permanentEvent(fmt.Errorf("parse topic agent_id: %w", err))
		}
		if agentVal.Sym == nil {
			return permanentEvent(fmt.Errorf("attestation event topic agent_id is not a symbol"))
		}
		agentID = string(*agentVal.Sym)
	}

	// Parse risk_score from value
	riskScoreBps := 0
	var val xdr.ScVal
	err = xdr.SafeUnmarshalBase64(event.Value, &val)
	if err == nil {
		riskScoreBps = int(xdrutil.ParseU32(val))
	} else {
		return permanentEvent(fmt.Errorf("parse attestation value: %w", err))
	}

	err = db.UpdateInvoiceAttestation(ctx, tx, invoiceID, agentID, "", riskScoreBps, ledgerClosedAt)
	if err != nil {
		return err
	}

	slog.Info("Indexed event: AttestationSubmitted", "id", invoiceID, "agentID", agentID, "riskScoreBps", riskScoreBps)
	return nil
}

// handleDeliveryEvidenceRecorded parses delivery_evidence_recorded.
// Topic format: ["delivery_evidence_recorded", invoice_id_bytes, actor_address].
// Value: evidence_hash (BytesN<32>).
func (l *EventListener) handleDeliveryEvidenceRecorded(ctx context.Context, tx db.Querier, event SorobanEvent) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for delivery evidence event"))
	}

	var idVal xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal); err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("delivery evidence event: topic invoice_id is not bytes"))
	}

	var val xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Value, &val); err != nil {
		return permanentEvent(fmt.Errorf("parse delivery evidence hash: %w", err))
	}
	evidenceHash := xdrutil.ParseBytes(val)
	if evidenceHash == "" {
		return permanentEvent(fmt.Errorf("delivery evidence event: value is not a byte hash"))
	}

	if err := db.UpdateInvoiceDeliveryEvidence(ctx, tx, invoiceID, evidenceHash); err != nil {
		return err
	}

	slog.Info("Indexed event: DeliveryEvidenceRecorded", "id", invoiceID, "evidenceHash", evidenceHash)
	return nil
}

// handleBuyerListingAcknowledged parses buyer_listing_acknowledged.
// Topic format: ["buyer_listing_acknowledged", invoice_id_bytes, buyer_address].
// Value: () (void).
func (l *EventListener) handleBuyerListingAcknowledged(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for buyer listing acknowledgement event"))
	}

	var idVal xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal); err != nil {
		return permanentEvent(fmt.Errorf("parse topic invoice_id: %w", err))
	}
	invoiceID := xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return permanentEvent(fmt.Errorf("buyer listing acknowledgement event: topic invoice_id is not bytes"))
	}

	if err := db.UpdateInvoiceBuyerAcknowledged(ctx, tx, invoiceID, ledgerClosedAt); err != nil {
		return err
	}

	slog.Info("Indexed event: BuyerListingAcknowledged", "id", invoiceID, "acknowledgedAt", ledgerClosedAt)
	return nil
}

func (l *EventListener) handleRegistrationEvent(ctx context.Context, tx db.Querier, event SorobanEvent, ledgerClosedAt int64, eventName string) error {
	// Topic format: ["issuer_registered" / "buyer_registered", account_address]
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for registration event"))
	}

	var addrVal xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Topic[1], &addrVal); err != nil {
		return permanentEvent(fmt.Errorf("parse registration address topic: %w", err))
	}
	address := xdrutil.ParseAddress(addrVal)
	if address == "" {
		return permanentEvent(fmt.Errorf("registration event value: topic address is not a valid address"))
	}

	logData := map[string]interface{}{
		"address": address,
	}
	if err := db.LogEvent(ctx, tx, event.ID, event.ContractID, event.Ledger, ledgerClosedAt, eventName, logData); err != nil {
		return err
	}

	slog.Info("Indexed event: registration", "event", eventName, "address", address)
	return nil
}

// --- pool_contract event handlers ------------------------------------------
//
// Pool events change no invoice row, so these handlers only decode the topics
// and value into logData. The handleEvent tail then persists that data to
// events_log and enqueues the webhook deliveries in the same transaction as
// everything else — which is what finally lets the pool.* envelopes the
// webhook package already builds actually fire (issue #878).
//
// Topic/value layouts follow the contract event catalog
// (TrusTrove-contract: docs/EVENTS.md and contracts/pool/src/events.rs). Each
// event accepts both the published symbol (lp_deposited, lp_withdrawn,
// repayment_received, invoice_defaulted) and the function-style name the
// listener historically matched on, so renaming either side cannot silently
// drop the event again.

// handlePoolDeposit parses a pool deposit. Topic format:
// ["deposit"/"lp_deposited", lp_address]; value: (usdc_amount, shares_issued).
func (l *EventListener) handlePoolDeposit(event SorobanEvent, logData map[string]interface{}) error {
	account, amount, shares, err := parsePoolLPEvent(event, "deposit")
	if err != nil {
		return err
	}
	logData["account"] = account
	logData["amount"] = amount
	logData["shares"] = shares
	slog.Info("Indexed event: PoolDeposit", "account", account, "amount", amount, "shares", shares)
	return nil
}

// handlePoolWithdrawal parses a pool withdrawal. Topic format:
// ["withdraw"/"lp_withdrawn", lp_address]; value: (usdc_amount, shares_burned).
func (l *EventListener) handlePoolWithdrawal(event SorobanEvent, logData map[string]interface{}) error {
	account, amount, shares, err := parsePoolLPEvent(event, "withdraw")
	if err != nil {
		return err
	}
	logData["account"] = account
	logData["amount"] = amount
	logData["shares"] = shares
	slog.Info("Indexed event: PoolWithdrawal", "account", account, "amount", amount, "shares", shares)
	return nil
}

// handlePoolYieldDistributed parses the yield-distribution event emitted by
// receive_repayment(). Topic format: ["receive_repayment"/
// "repayment_received", invoice_id]; value: (amount, lp_yield[,
// protocol_cut]). The third tuple element is deliberately ignored — the
// pool.yield_distributed envelope has no field for the protocol's cut.
// invoice_id in topic[1] is picked up by the handleEvent tail.
func (l *EventListener) handlePoolYieldDistributed(event SorobanEvent, logData map[string]interface{}) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for pool yield event"))
	}
	var invoiceIDVal xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Topic[1], &invoiceIDVal); err != nil {
		return permanentEvent(fmt.Errorf("parse pool yield invoice_id topic: %w", err))
	}
	if xdrutil.ParseBytes(invoiceIDVal) == "" {
		return permanentEvent(fmt.Errorf("pool yield event topic invoice_id is not bytes"))
	}

	var val xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Value, &val); err != nil {
		return permanentEvent(fmt.Errorf("parse pool yield value: %w", err))
	}
	amount, yieldAmount := parseU128Pair(val)
	logData["amount"] = amount
	logData["yield_amount"] = yieldAmount
	// If a future/event variant includes the LP account in topic[2], capture it.
	if len(event.Topic) >= 3 {
		var addrVal xdr.ScVal
		if err := xdr.SafeUnmarshalBase64(event.Topic[2], &addrVal); err != nil {
			return permanentEvent(fmt.Errorf("parse pool yield account topic: %w", err))
		}
		addr := xdrutil.ParseAddress(addrVal)
		if addr == "" {
			return permanentEvent(fmt.Errorf("pool yield event topic account is not an address"))
		}
		logData["account"] = addr
	}
	slog.Info("Indexed event: PoolYieldDistributed", "amount", amount, "yield", yieldAmount)
	return nil
}

// handlePoolDefault parses the pool's default-handling event: handle_default()
// publishes "invoice_defaulted" with the pool's loss. Topic format:
// ["invoice_defaulted", invoice_id]; value: u128 loss amount. invoice_id in
// topic[1] is picked up by the handleEvent tail.
func (l *EventListener) handlePoolDefault(event SorobanEvent, logData map[string]interface{}) error {
	if len(event.Topic) < 2 {
		return permanentEvent(fmt.Errorf("invalid topic length for pool default event"))
	}
	var invoiceIDVal xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Topic[1], &invoiceIDVal); err != nil {
		return permanentEvent(fmt.Errorf("parse pool default invoice_id topic: %w", err))
	}
	if xdrutil.ParseBytes(invoiceIDVal) == "" {
		return permanentEvent(fmt.Errorf("pool default event topic invoice_id is not bytes"))
	}

	var val xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Value, &val); err != nil {
		return permanentEvent(fmt.Errorf("parse pool default value: %w", err))
	}
	loss, _ := parseU128Pair(val)
	logData["amount"] = loss
	slog.Info("Indexed event: PoolDefaultHandled", "loss", loss)
	return nil
}

// parsePoolLPEvent decodes the shape the pool's deposit and withdraw events
// share: topic[1] is the LP address and the value is a 2-tuple of u128s
// (amount, shares issued/burned).
func parsePoolLPEvent(event SorobanEvent, kind string) (account, amount, shares string, err error) {
	if len(event.Topic) < 2 {
		return "", "", "", permanentEvent(fmt.Errorf("invalid topic length for pool %s event", kind))
	}
	var addrVal xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Topic[1], &addrVal); err != nil {
		return "", "", "", permanentEvent(fmt.Errorf("parse pool %s lp topic: %w", kind, err))
	}
	account = xdrutil.ParseAddress(addrVal)
	if account == "" {
		return "", "", "", permanentEvent(fmt.Errorf("pool %s event: topic lp address is not a valid address", kind))
	}
	var val xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Value, &val); err != nil {
		return "", "", "", permanentEvent(fmt.Errorf("parse pool %s value: %w", kind, err))
	}
	amount, shares = parseU128Pair(val)
	return account, amount, shares, nil
}

// parseU128Pair reads the (primary, secondary) u128 pair the pool contract
// publishes as an ScVec tuple. A scalar u128 (primary only) and a missing
// secondary element are tolerated: xdrutil returns "0"/"" for anything that
// is not a u128, so an event whose contract reported fewer fields still
// indexes instead of wedging the poller on a retry loop.
func parseU128Pair(val xdr.ScVal) (string, string) {
	if val.Type != xdr.ScValTypeScvVec || val.Vec == nil || *val.Vec == nil {
		return xdrutil.ParseU128(val), ""
	}
	elems := **val.Vec
	primary := ""
	if len(elems) > 0 {
		primary = xdrutil.ParseU128(elems[0])
	}
	secondary := ""
	if len(elems) > 1 {
		secondary = xdrutil.ParseU128(elems[1])
	}
	return primary, secondary
}

// resolveLedgerClosedAt returns the close time of the event's ledger in Unix
// seconds. The event payload's ledgerClosedAt is preferred; when it is missing
// or malformed a warning is logged with the event id and the close time is
// fetched from getLedgers instead of silently stamping the indexing wall clock.
// The wall clock is only a last resort when that lookup also fails (issue #1446).
func (l *EventListener) resolveLedgerClosedAt(ctx context.Context, event SorobanEvent) int64 {
	if event.LedgerClosedAt != "" {
		if t, err := time.Parse(time.RFC3339, event.LedgerClosedAt); err == nil {
			return t.Unix()
		}
	}
	slog.Warn("Could not parse event ledgerClosedAt; looking up ledger close time",
		"eventId", event.ID, "ledger", event.Ledger, "ledgerClosedAt", event.LedgerClosedAt)

	if event.Ledger > 0 {
		closeTime, err := l.getLedgerCloseTime(ctx, event.Ledger)
		if err == nil && closeTime > 0 {
			return closeTime
		}
		if err != nil {
			slog.Warn("Could not look up ledger close time; falling back to current time",
				"eventId", event.ID, "ledger", event.Ledger, "error", err)
		}
	}
	return time.Now().Unix()
}

// handleEvent applies one contract event atomically. The event's state
// change (invoice insert/update), its events_log row — which is what marks
// the event as processed for de-duplication — and its webhook_deliveries
// rows are all written in a single transaction (issue #925). Any failure
// rolls the whole unit of work back and is returned to the caller, so the
// poller retries the ledger instead of advancing past a half-processed event.
func (l *EventListener) handleEvent(ctx context.Context, event SorobanEvent) error {
	if len(event.Topic) == 0 {
		return permanentEvent(fmt.Errorf("event topic is empty"))
	}

	var topicVal xdr.ScVal
	err := xdr.SafeUnmarshalBase64(event.Topic[0], &topicVal)
	if err != nil {
		return permanentEvent(fmt.Errorf("parse first topic: %w", err))
	}
	if topicVal.Sym == nil {
		return permanentEvent(fmt.Errorf("first topic is not a symbol"))
	}
	eventName := string(*topicVal.Sym)

	// Resolve the ledger close time from the event, the RPC, or as a last
	// resort the current clock (issue #1446).
	ledgerClosedAt := l.resolveLedgerClosedAt(ctx, event)

	// handled tracks whether the event matched a known handler, so the
	// indexed-event counter is only incremented for events this listener
	// actually applied (not the default "skip" branch or an early return).
	handled := false
	err = db.WithTx(ctx, func(tx pgx.Tx) error {
		// logData is the structured payload persisted with the event in
		// events_log and handed to the webhook dispatcher. Pool handlers fill
		// it while parsing; for invoice events the keys are extracted after
		// the switch below.
		logData := map[string]interface{}{
			"event_id": event.ID,
			"tx_hash":  event.TxHash,
			"ledger":   event.Ledger,
		}

		switch eventName {
		case "create", "InvoiceCreated":
			err = l.handleInvoiceCreated(ctx, tx, event, ledgerClosedAt)
		case "list_for_financing", "InvoiceListed":
			err = l.handleInvoiceListed(ctx, tx, event)
		case "fund_invoice", "InvoiceFunded":
			err = l.handleInvoiceFunded(ctx, tx, event, ledgerClosedAt)
		case "mark_shipped", "InvoiceShipped":
			err = l.handleInvoiceShipped(ctx, tx, event, ledgerClosedAt)
		case "confirm_delivery", "DeliveryConfirmed":
			err = l.handleDeliveryConfirmed(ctx, tx, event, ledgerClosedAt)
		case "repay", "InvoiceRepaid":
			err = l.handleInvoiceRepaid(ctx, tx, event, ledgerClosedAt)
		case "trigger_default", "InvoiceDefaulted":
			err = l.handleInvoiceDefaulted(ctx, tx, event)
		case "submit_attestation", "AttestationSubmitted":
			err = l.handleAttestationSubmitted(ctx, tx, event, ledgerClosedAt)
		case "record_delivery_evidence", "delivery_evidence_recorded":
			err = l.handleDeliveryEvidenceRecorded(ctx, tx, event)
		case "acknowledge_listing", "buyer_listing_acknowledged":
			err = l.handleBuyerListingAcknowledged(ctx, tx, event, ledgerClosedAt)
		case "issuer_registered", "buyer_registered":
			// Registry contract registrations are logged (and de-duplicated)
			// via events_log inside this transaction but have no invoice
			// fan-out, so they short-circuit the tail below.
			return l.handleRegistrationEvent(ctx, tx, event, ledgerClosedAt, eventName)
		case "deposit", "lp_deposited":
			err = l.handlePoolDeposit(event, logData)
		case "withdraw", "lp_withdrawn":
			err = l.handlePoolWithdrawal(event, logData)
		case "receive_repayment", "repayment_received", "yield_distribution":
			err = l.handlePoolYieldDistributed(event, logData)
		case "handle_default", "invoice_defaulted":
			err = l.handlePoolDefault(event, logData)
		default:
			slog.Debug("Skipping unhandled contract event", "name", eventName)
			return nil
		}
		if errors.Is(err, db.ErrInvalidInvoiceTransition) {
			slog.Warn("Ignoring stale invoice event", "eventId", event.ID, "event", eventName, "error", err)
			return db.LogEvent(ctx, tx, event.ID, event.ContractID, event.Ledger, ledgerClosedAt, eventName, event.Value)
		}
		if err != nil {
			return fmt.Errorf("handler for %s failed: %w", eventName, err)
		}
		handled = true

		// Try to extract invoice_id from topic[1] for events that carry it
		if len(event.Topic) >= 2 && eventName != "create" && eventName != "InvoiceCreated" {
			var topicVal xdr.ScVal
			if err := xdr.SafeUnmarshalBase64(event.Topic[1], &topicVal); err == nil {
				invoiceID := xdrutil.ParseBytes(topicVal)
				if invoiceID != "" {
					logData["invoice_id"] = invoiceID
				}
			}
		}

		// For InvoiceCreated, extract from the value payload
		if eventName == "create" || eventName == "InvoiceCreated" {
			var val xdr.ScVal
			if err := xdr.SafeUnmarshalBase64(event.Value, &val); err == nil {
				if idVal, ok := xdrutil.GetMapVal(val, "id"); ok {
					logData["invoice_id"] = xdrutil.ParseBytes(idVal)
				}
				if issuerVal, ok := xdrutil.GetMapVal(val, "issuer"); ok {
					logData["issuer"] = xdrutil.ParseAddress(issuerVal)
				}
				if buyerVal, ok := xdrutil.GetMapVal(val, "buyer"); ok {
					logData["buyer"] = xdrutil.ParseAddress(buyerVal)
				}
			}
		}

		// Mark the event processed in the same transaction as the state
		// change: a failed insert must roll the state change back (and vice
		// versa) so the poller re-processes a consistent unit of work instead
		// of advancing past a half-applied event.
		if err := db.LogEventWithTxHash(ctx, tx, event.ID, event.TxHash, event.ContractID, event.Ledger, ledgerClosedAt, eventName, logData); err != nil {
			return fmt.Errorf("log event: %w", err)
		}

		// Enqueue webhook deliveries on the same transaction (issue #925):
		// the fan-out either commits with the event or is retried with it.
		// Events the switch above does not recognise never reach this point —
		// the default branch skips them before any row is written.
		if l.dispatcher != nil {
			if err := l.dispatcher.EnqueueDeliveries(ctx, tx, eventName, l.webhookDispatchData(ctx, tx, eventName, event, ledgerClosedAt, logData)); err != nil {
				return fmt.Errorf("enqueue webhook deliveries: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		if errors.Is(err, db.ErrInvoiceNotFound) {
			slog.Warn("Invoice event references an unknown invoice; retrying", "eventId", event.ID, "event", eventName, "error", err)
		}
		return err
	}
	// Count only committed events so a rolled-back transaction is never
	// reported as indexed.
	if handled {
		api.InvoicesIndexed.WithLabelValues(eventName).Inc()
	}
	return nil
}

// webhookDispatchData builds the data map webhook.Dispatcher turns into an
// envelope. The invoice fields come from the row the handler just wrote (read
// back through tx so an in-flight transaction sees its own writes) rather
// than from the event, so every documented payload field — status,
// face_value, due_date and the lifecycle timestamps — is populated.
func (l *EventListener) webhookDispatchData(ctx context.Context, tx db.Querier, eventName string, event SorobanEvent, ledgerClosedAt int64, logData map[string]interface{}) map[string]interface{} {
	data := make(map[string]interface{}, len(logData)+16)
	for k, v := range logData {
		data[k] = v
	}
	data["event_id"] = event.ID
	data["ledger"] = event.Ledger
	data["contract_id"] = event.ContractID
	// occurred_at in the envelope is derived from this, not from wall-clock
	// time, so a re-indexed historical event keeps its on-chain timestamp.
	data["ledger_closed_at"] = ledgerClosedAt

	invoiceID, _ := data["invoice_id"].(string)
	if invoiceID == "" {
		return data
	}

	invoice, err := db.GetInvoiceByID(ctx, tx, invoiceID)
	if err != nil {
		slog.Error("Failed to load invoice for webhook payload", "invoice_id", invoiceID, "error", err)
	} else if invoice != nil {
		addInvoiceFields(data, invoice)
	}

	return data
}

// addInvoiceFields copies the persisted invoice columns into the dispatch data
// under the keys webhook.BuildEnvelope reads.
func addInvoiceFields(data map[string]interface{}, invoice *db.DbInvoice) {
	data["issuer"] = invoice.Issuer
	data["buyer"] = invoice.Buyer
	data["face_value"] = invoice.FaceValue
	data["discount_bps"] = invoice.DiscountBps
	data["funded_amount"] = invoice.FundedAmount
	data["due_date"] = invoice.DueDate
	data["status"] = invoice.Status
	data["created_at"] = invoice.CreatedAt
	data["funded_at"] = invoice.FundedAt
	data["shipped_at"] = invoice.ShippedAt
	data["buyer_confirmed_at"] = invoice.BuyerConfirmedAt
	data["repaid_at"] = invoice.RepaidAt
}
