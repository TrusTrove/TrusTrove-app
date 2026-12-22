# Indexer API Documentation

## Overview
The indexer provides robust event streaming, webhook subscriptions with a pause switch, sample preview endpoints, and a consistent problem-details error envelope.

## Error Envelope
All error responses adhere to a consistent problem-details JSON structure:
```json
{
  "code": "INVALID_REQUEST",
  "message": "Validation failed",
  "requestId": "req_12345",
  "fieldErrors": [
    {
      "field": "contractId",
      "message": "Invalid Stellar contract address"
    }
  ]
}
```

## Event Provenance
Public event responses include network passphrase, contract ID, ledger, transaction hash, and event ID.

## Webhook Preview Endpoint
GET `/api/v1/webhooks/preview/{eventType}` returns sample payloads for supported event types.

## Webhook Pause Switch
Authenticated subscription owners can pause and resume subscriptions via PATCH `/api/v1/webhooks/subscriptions/{id}/pause`.
