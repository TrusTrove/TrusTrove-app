package api

import (
	"encoding/json"
	"net/http"
	"time"


)

// HandleGetWebhookEventTypePreview returns sample payloads for each supported
// public event type with signature fields and no live user data.
func (h *APIHandler) HandleGetWebhookEventTypePreview(w http.ResponseWriter, r *http.Request) {
	timeStamp := time.Unix(1735516800, 0)
	const sampleSecret = "whsec_preview_example_secret"
	const sampleBody = `{"schema_version":"1.0","event_type":"invoice.created","event_id":"evt_preview_123","occurred_at":"2024-12-30T00:00:00Z","ledger":1234567,"contract_id":"CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C","data":{"invoice_id":"INV_PREVIEW_001","issuer":"GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5","buyer":"GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN","face_value":"1000000000","discount_bps":200,"due_date":1735689600,"status":"Created"}}`
	// Demonstration signature fields as expected by integrators verifying webhook deliveries
	signatures := map[string]string{
		"timestamp": "1735516800",
		"signature": "sha256=d34db33f55555555555555555555555555555555555555555555555555555555",
	}

	types := []string{
		"invoice.created",
		"invoice.funded",
		"invoice.repaid",
		"invoice.defaulted",
		"invoice.listed",
		"invoice.shipped",
		"invoice.confirmed",
		"pool.deposit",
		"pool.withdrawal",
		"pool.yield_distributed",
	}
	previews := make([]map[string]interface{}, 0, len(types))

	for _, evt := range types {
		var data json.RawMessage
		var contractID = "CABGWVIZFF62FG67ZGFEP67NEEY4WYTMFURDMFTKKNRDAFPKPOJDTN4C"

		switch evt {
		case "invoice.created", "invoice.funded", "invoice.repaid", "invoice.defaulted", "invoice.listed", "invoice.shipped", "invoice.confirmed":
			raw, _ := json.Marshal(struct {
				InvoiceID   string `json:"invoice_id"`
				Issuer      string `json:"issuer"`
				Buyer       string `json:"buyer"`
				FaceValue   string `json:"face_value"`
				DiscountBps int    `json:"discount_bps"`
				DueDate     int64  `json:"due_date"`
				Status      string `json:"status"`
			}{
				InvoiceID:   "INV_PREVIEW_001",
				Issuer:      "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
				Buyer:       "GAAZI4TCR3TY5OJHCTJC2A4QSY6CJWJH5IAJTGKIN2ER7LBNVKOCCWN",
				FaceValue:   "1000000000",
				DiscountBps: 200,
				DueDate:     1735689600,
				Status:      evt,
			})
			data = raw
		case "pool.deposit", "pool.withdrawal", "pool.yield_distributed":
			raw, _ := json.Marshal(struct {
				Account     string `json:"account"`
				Amount      string `json:"amount"`
				Shares      string `json:"shares"`
				NewBalance  string `json:"new_balance"`
				YieldAmount string `json:"yield_amount"`
				TotalShares string `json:"total_shares"`
			}{
				Account:     "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5",
				Amount:      "5000000000",
				Shares:      "5000000000",
				NewBalance:  "10000000000",
				YieldAmount: "125000000",
				TotalShares: "50000000000",
			})
			data = raw
		}

		envelope := struct {
			SchemaVersion string          `json:"schema_version"`
			EventType     string          `json:"event_type"`
			EventID       string          `json:"event_id"`
			OccurredAt    time.Time       `json:"occurred_at"`
			Ledger        uint32          `json:"ledger"`
			ContractID    string          `json:"contract_id"`
			Data          json.RawMessage `json:"data"`
		}{
			SchemaVersion: "1.0",
			EventType:     evt,
			EventID:       "evt_preview_123",
			OccurredAt:    timeStamp,
			Ledger:        1234567,
			ContractID:    contractID,
			Data:          data,
		}

		previews = append(previews, map[string]interface{}{
			"event_type":      string(evt),
			"sample_envelope": envelope,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"event_types": previews,
		"signature_example": map[string]interface{
			"header_name":           "X-TrusTrove-Signature",
			"timestamp_header_name": "X-TrusTrove-Timestamp",
			"algorithm":             "HMAC-SHA256",
			"sample_timestamp":      signatures["timestamp"],
			"sample_signature":      signatures["signature"],
		},
	})
}
