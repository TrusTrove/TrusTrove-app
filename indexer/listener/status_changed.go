package listener

import (
	"context"
	"fmt"
	"log/slog"
	"math"

	"trusttrove/indexer/db"
	"trusttrove/indexer/xdrutil"

	"github.com/stellar/go-stellar-sdk/xdr"
)

var invoiceStatusByDiscriminant = [...]string{
	"Created",
	"Listed",
	"Funded",
	"Active",
	"Confirmed",
	"Repaid",
	"Defaulted",
	"Expired",
	"Cancelled",
}

func parseInvoiceStatusScVal(val xdr.ScVal) (string, error) {
	switch val.Type {
	case xdr.ScValTypeScvSymbol:
		if val.Sym == nil || *val.Sym == "" {
			return "", fmt.Errorf("empty status symbol")
		}
		return string(*val.Sym), nil
	case xdr.ScValTypeScvVec:
		if val.Vec == nil || *val.Vec == nil || len(**val.Vec) != 1 {
			return "", fmt.Errorf("invalid status enum vec")
		}
		elem := (**val.Vec)[0]
		if elem.Type != xdr.ScValTypeScvSymbol || elem.Sym == nil || *elem.Sym == "" {
			return "", fmt.Errorf("status enum vec element is not a symbol")
		}
		return string(*elem.Sym), nil
	case xdr.ScValTypeScvU32:
		if val.U32 == nil || int(*val.U32) >= len(invoiceStatusByDiscriminant) {
			return "", fmt.Errorf("invalid status discriminant")
		}
		return invoiceStatusByDiscriminant[*val.U32], nil
	default:
		return "", fmt.Errorf("unsupported status ScVal type %v", val.Type)
	}
}

func parseInvoiceStatusChangedEvent(event SorobanEvent) (invoiceID, fromStatus, toStatus string, revision int64, err error) {
	if len(event.Topic) < 2 {
		return "", "", "", 0, fmt.Errorf("invalid topic length for invoice_status_changed event")
	}
	var idVal xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Topic[1], &idVal); err != nil {
		return "", "", "", 0, fmt.Errorf("parse topic invoice_id: %w", err)
	}
	invoiceID = xdrutil.ParseBytes(idVal)
	if invoiceID == "" {
		return "", "", "", 0, fmt.Errorf("invoice_status_changed topic[1] is not valid invoice_id bytes")
	}

	var val xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(event.Value, &val); err != nil {
		return "", "", "", 0, fmt.Errorf("parse value: %w", err)
	}
	if val.Type != xdr.ScValTypeScvVec || val.Vec == nil || *val.Vec == nil || len(**val.Vec) < 3 {
		return "", "", "", 0, fmt.Errorf("invoice_status_changed value must be a (from, to, revision) tuple")
	}
	elems := **val.Vec
	fromStatus, err = parseInvoiceStatusScVal(elems[0])
	if err != nil {
		return "", "", "", 0, fmt.Errorf("parse from status: %w", err)
	}
	toStatus, err = parseInvoiceStatusScVal(elems[1])
	if err != nil {
		return "", "", "", 0, fmt.Errorf("parse to status: %w", err)
	}
	if elems[2].Type != xdr.ScValTypeScvU64 || elems[2].U64 == nil {
		return "", "", "", 0, fmt.Errorf("revision is not a u64")
	}
	rawRev := uint64(*elems[2].U64)
	if rawRev == 0 || rawRev > math.MaxInt64 {
		return "", "", "", 0, fmt.Errorf("invalid status revision %d", rawRev)
	}
	return invoiceID, fromStatus, toStatus, int64(rawRev), nil
}

func (l *EventListener) handleInvoiceStatusChanged(
	ctx context.Context,
	tx db.Querier,
	event SorobanEvent,
	ledgerClosedAt int64,
	eventName string,
	logData map[string]interface{},
) error {
	invoiceID, fromStatus, toStatus, revision, err := parseInvoiceStatusChangedEvent(event)
	if err != nil {
		return err
	}

	res, err := db.ReconcileInvoiceStatusChanged(ctx, tx, invoiceID, fromStatus, toStatus, revision)
	if err != nil {
		return err
	}

	if res.Applied {
		if res.FromMismatch {
			slog.Warn(
				"Invoice status mismatch on invoice_status_changed",
				"id", invoiceID,
				"from", fromStatus,
				"stored_status", res.PreviousStatus,
				"to", toStatus,
				"revision", revision,
				"stored_revision", res.PreviousRevision,
			)
		}
		slog.Info(
			"Indexed event: invoice_status_changed",
			"id", invoiceID,
			"from", fromStatus,
			"to", toStatus,
			"revision", revision,
		)
		if toStatus == "Funded" || toStatus == "Repaid" || toStatus == "Defaulted" {
			l.markPoolStatsDirty(event.ID)
		}
	} else {
		slog.Debug(
			"Ignoring stale or duplicate invoice_status_changed event",
			"id", invoiceID,
			"from", fromStatus,
			"to", toStatus,
			"revision", revision,
			"stored_status", res.PreviousStatus,
			"stored_revision", res.PreviousRevision,
		)
	}

	logData["invoice_id"] = invoiceID
	logData["from"] = fromStatus
	logData["to"] = toStatus
	logData["revision"] = revision
	logData["applied"] = res.Applied

	if err := db.LogEventWithTxHash(ctx, tx, event.ID, event.TxHash, event.ContractID, event.Ledger, ledgerClosedAt, eventName, logData); err != nil {
		return fmt.Errorf("log event: %w", err)
	}
	return nil
}
