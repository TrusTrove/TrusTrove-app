# Indexer API Reference

The Go indexer runs at `https://trusttrove-app.onrender.com` in production
and `http://localhost:8080` in local development.

All amounts are returned as strings to preserve u128 precision.

## GET /health

Health check. Returns 200 if the indexer is running.

```json
{ "status": "ok" }
```

Returns 503 with `{"status": "degraded", "error": "..."}` when the listener or database is unavailable.

`/health` is a liveness check and ignores ledger lag, so an indexer that is catching up is not restarted.

## GET /ready

Readiness check for load balancers. Returns 200 when the database and listener are healthy and the indexer is not sustainedly behind the chain.

```json
{ "status": "ready", "max_ledger_lag": 100, "ledger_lag": 2 }
```

Returns 503 with `"status": "unavailable"` when a dependency check fails, or when lag has stayed above `INDEXER_MAX_LEDGER_LAG` (default 100 ledgers) for `INDEXER_LAG_SUSTAIN_SECONDS` (default 60). A short spike does not fail readiness, and `INDEXER_MAX_LEDGER_LAG=0` disables the lag check. `ledger_lag` is omitted until the listener has reported a value. Lag is the distance between the chain tip reported by Soroban RPC and the ledger the listener has processed up to.

## GET /ledger-gaps

Lists ledgers the indexer skipped. The listener records each ledger range it finishes processing; a hole between two ranges is a gap.

```json
{ "gap_count": 1, "gaps": [{ "from_ledger": 1200, "to_ledger": 1249 }] }
```

Both bounds are inclusive. A gap is cleared only by a successful backfill that covers it (`go run ./cmd/backfill --from-ledger 1200 --to-ledger 1249` from `indexer/`); a failed or partial backfill leaves the uncovered ledgers listed. `gaps` is an empty array when there are none.

## GET /metrics

Prometheus-format metrics for the indexer service. No JWT required. Webhook delivery timing is exposed as the histograms `trustrove_webhook_queue_age_seconds` and `trustrove_webhook_delivery_latency_seconds`, labelled only by `outcome` (`delivered`, `retried`, `dead_lettered`).

## Error responses

Error responses use `text/plain` format (via `http.Error`), not JSON:

```
invoice not found
invalid face value
```

## GET /invoices

Returns invoices with optional filtering.

**Query parameters:**

- `status` — filter by status: `Created`, `Listed`, `Funded`, `Active`, `Confirmed`, `Repaid`, `Defaulted`
- `issuer` — filter by issuer Stellar address
- `page` — page number (default: 1)
- `limit` — results per page (default: 20, max: 100)

**Response:**

```json
{
  "data": [
    {
      "id": "abc123...",
      "issuer": "GABC...",
      "buyer": "GDEF...",
      "face_value": "10000000000000",
      "funded_amount": "9800000000000",
      "discount_bps": 200,
      "due_date": 1750000000,
      "status": "Listed",
      "created_at": 1748000000
    }
  ],
  "total": 47,
  "page": 1,
  "limit": 20,
  "totalPages": 3
}
```

## GET /invoices/:id

Returns a single invoice by ID.

## GET /pool/stats

Returns current pool statistics aggregated from indexed events.

```json
{
  "total_deposits": "1000000000000000",
  "total_funded": "750000000000000",
  "available_liquidity": "250000000000000",
  "utilization_rate_bps": 7500,
  "total_yield_distributed": "15000000000000",
  "active_invoice_count": 12,
  "total_shares": "1000000000000",
  "updated_at": "2025-05-24T12:00:00Z"
}
```

## GET /pool/exposure/by-issuer

Returns active funded principal grouped by issuer for `Funded`, `Active`, and `Confirmed` invoices.

```json
[
  {
    "issuer": "GABC...",
    "active_principal": "10000000",
    "invoice_count": 2,
    "share_of_total_bps": 10000
  }
]
```

Rows are ordered by `active_principal DESC, issuer ASC`. `active_principal` is an exact decimal string (stroops) and `share_of_total_bps` is an integer share of total active principal.

> **Deprecated route:** `/pool/exposure-by-issuer` is the old name of this endpoint. It returns the same body and is deprecated; see [Deprecation policy](#deprecation-policy).

## GET /pool/position/:address

Returns the LP position for a given Stellar address.

```json
{
  "shares": "1000000000000",
  "usdc_value": "1015000000000",
  "yield_earned": "15000000000",
  "deposit_count": 3
}
```

## Deprecation policy

When a route or response field is renamed or removed, the old name keeps working until a published sunset date, at least six months after it is deprecated. Every response from a deprecated route carries:

| Header                                                      | Meaning                                                                                                  |
| ----------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| `Deprecation: @1797897600`                                  | When the route was deprecated, as `@<unix seconds>` ([RFC 9745](https://www.rfc-editor.org/rfc/rfc9745)) |
| `Sunset: Thu, 01 Jul 2027 00:00:00 GMT`                     | When it may be removed ([RFC 8594](https://www.rfc-editor.org/rfc/rfc8594))                              |
| `Link: </pool/exposure/by-issuer>; rel="successor-version"` | The replacement                                                                                          |

Currently deprecated:

| Deprecated                     | Replacement                                    | Deprecated on | Sunset     |
| ------------------------------ | ---------------------------------------------- | ------------- | ---------- |
| `GET /pool/exposure-by-issuer` | `GET /pool/exposure/by-issuer` (same response) | 2026-12-22    | 2027-07-01 |

Clients should watch for the `Deprecation` header and move to the successor before the sunset date. The replacement route sends none of these headers.

## Read response watermark

Read endpoints that expose indexed state (`/events`, `/invoices`, `/invoices/{id}`, `/invoices/{id}/events`, `/pool/stats`, `/pool/exposure/by-issuer`, `/stats`) include:

- `X-Indexer-Ledger`: latest processed ledger known by the indexer
- `X-Indexer-Ledger-Closed-At`: Unix seconds close time for that ledger (when known)

## GET /events

Returns indexed Soroban events. Supports `limit` and optional `issuer` filter.

Cursor pagination (stable under active indexing):

- `GET /events?cursor=&limit=20` returns `{ "data": [...], "limit": 20, "next_cursor": "..." }`
- pass `next_cursor` as `cursor` to fetch the next page
- ordering: `ledger_closed_at DESC, ledger DESC, id DESC`

## GET /invoices/:id/events

Returns the event history for one invoice ordered by `ledger_closed_at ASC, ledger ASC, id ASC`, including ledger and transaction/event identifiers. Returns `[]` for an invoice with no indexed events.

## GET /stats

Protocol-level aggregated statistics for the landing page.

```json
{
  "total_usdc_financed": "5000000000000000",
  "active_invoice_count": 12,
  "total_invoices": 47,
  "total_repaid": 31,
  "total_defaulted": 2,
  "average_yield_bps": 210,
  "pool_utilization_bps": 7500,
  "registered_issuers": 8
}
```

How the aggregates are derived from invoice `status`:

| Field                  | Statuses included                                                  |
| ---------------------- | ------------------------------------------------------------------ |
| `total_usdc_financed`  | `Funded`, `Active`, `Confirmed`, `Repaid` (sum of `funded_amount`) |
| `active_invoice_count` | `Funded`, `Active`, `Confirmed` (capital deployed, not yet repaid) |
| `total_repaid`         | `Repaid`                                                           |
| `total_defaulted`      | `Defaulted`                                                        |
| `average_yield_bps`    | `Funded`, `Active`, `Confirmed`, `Repaid` (mean `discount_bps`)    |

`registered_issuers` is different: it is the number of distinct accounts
named by `issuer_registered` events from the registry contract, not the number
of accounts that appear on invoices. An issuer can register without financing
an invoice, and an invoice issuer may never have registered.

## GET /auth

Requests a SEP-10 authentication challenge for a Stellar account. No JWT required.

**Query parameters:**

- `address` — the Stellar public key to authenticate (required)

**Response:**

```json
{
  "transaction": "AAAAAgAAA...",
  "network_passphrase": "Test SDF Network ; September 2015"
}
```

## GET /auth/session

Returns the claims of the bearer token used for the request, so clients can
show the signed-in address and expiry without decoding the JWT themselves.
Requires `Authorization: Bearer <token>`; missing, malformed, tampered or
expired tokens return `401`. The token is never echoed back.

**Response:**

```json
{
  "subject": "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
  "issued_at": 1767225600,
  "expiry": 1767312000,
  "network": "Test SDF Network ; September 2015"
}
```

## POST /auth

Exchanges a signed SEP-10 challenge transaction for a JWT. No JWT required.

**Request body:**

```json
{
  "transaction": "AAAAAgAAA...signed..."
}
```

**Response:**

```json
{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "expires_in": 86400
}
```

## POST /invoices

Prepares an unsigned invoice creation transaction for the authenticated issuer
to sign. **Requires JWT** (`Authorization: Bearer <jwt>`). The server never
signs on behalf of the issuer. Send the signed transaction to
`POST /invoices/submit`.

**Request body:**

```json
{
  "buyer": "GBUYERAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
  "face_value": "10000000000",
  "due_date": 1790000000,
  "funding_asset": "CAKEWH7SJCXGV2MH2WZYIX3QDPTSSBQFXYVYBOWAGLNBBZMPLE2US6CS",
  "memo_hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "document_hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
}
```

**Accepted ranges:**

- `face_value` — decimal string, strictly positive, and at most `2^128 - 1`
  (i.e. `340282366920938463463374607431768211455`). Values outside this range,
  non-numeric strings, or strings longer than 40 digits are rejected with
  `400 invalid face value`. The amount is in stroops (1 USDC = 10,000,000
  stroops), matching the on-chain representation.
- `due_date` — Unix timestamp in seconds. Must be in the future and no more
  than 5 years (`maxDueDateHorizonSeconds`) from the time the request is
  validated. Timestamps in the past or beyond the horizon are rejected with
  `400 invalid due date`.
- `asset` — optional web-form asset symbol (`USDC` or `XLM`). `USDC` maps to
  the configured USDC SAC and `XLM` maps to the native XLM SAC. Mutually
  exclusive with `funding_asset`. An unsupported symbol returns `400 invalid
asset`.
- `funding_asset` — optional Stellar asset contract ID (`C...`). Mutually
  exclusive with `asset`. When both are omitted, the indexer derives the
  configured USDC SAC. An invalid ID returns `400`.
- `memo_hash` — optional 32-byte lowercase hex hash passed to the contract.
  When omitted, the contract gets `ScVal::Void`.
- `document_hash` — optional 32-byte lowercase hex document SHA-256 hash. It is
  attached to the prepared transaction as a memo hash, so the wallet signs it.

The prepared transaction uses the authenticated issuer as its source account
and carries the simulated Soroban data, resource fee and source-account auth
entries. Soroban source-account credentials mean the issuer's envelope
signature authorizes `issuer.require_auth()`; no separate auth-entry signature
is needed.

**Response (200):**

```json
{
  "invoice_id": "a3f8c1d27e904b6a8d5f0139c2e7ab64f0d8c3b19a6e52f7b4c0d91e8a2735bc",
  "transaction": "AAAAAgAAA...unsigned...",
  "network_passphrase": "Test SDF Network ; September 2015"
}
```

Sign `transaction` with the issuer wallet, then submit it.

## POST /invoices/submit

Submits the issuer-signed transaction from `POST /invoices`. **Requires JWT**
(`Authorization: Bearer <jwt>`).

The server checks that the transaction is a signed `create` invocation on the
configured invoice contract with the authenticated issuer as both transaction
source and `issuer` argument. It submits the transaction unchanged (it never
adds a signature), waits for confirmation, reads the invoice ID from the
transaction result, and stores the document hash from the memo when present.

**Request body:**

```json
{
  "transaction": "AAAAAgAAA...signed..."
}
```

**Response (201):**

```json
{
  "invoice_id": "a3f8c1d27e904b6a8d5f0139c2e7ab64f0d8c3b19a6e52f7b4c0d91e8a2735bc",
  "transaction_hash": "abc123...",
  "status": "SUCCESS"
}
```

Returns `403` when the transaction source or issuer argument does not match
the authenticated issuer. Returns `409` on a sequence conflict; prepare and sign
a fresh transaction.

## GET /events

Returns the most recent indexed Soroban events, newest first. No JWT required.

**Query parameters:**

- `limit` — number of events to return (default: 20)
- `issuer` — optional Stellar account address. When set, only events whose
  `data.invoice_id` belongs to an invoice issued by that account are returned,
  which is how the SME dashboard shows a user's own activity instead of the
  whole protocol. Pool-level and registry events carry no invoice reference, so
  they never appear in an issuer-scoped feed. A value that is not a valid
  Stellar address is rejected with `400 invalid issuer parameter`.

**Response:**

```json
[
  {
    "id": 1,
    "event_id": "abc123...",
    "contract_id": "CABC...",
    "ledger": 12345,
    "ledger_closed_at": 1748000000,
    "event_type": "invoice_created",
    "data": {},
    "invoice_issuer": "GBBD47IF6LWK7P7MDEVSCWR7DPUWV3NY3DTQEVFL4NAT4AQH3ZLLFLA5"
  }
]
```

`invoice_issuer` is resolved from the `invoices` table and is omitted when the
event does not refer to an indexed invoice.

## GET /backfill/jobs/:id

Reports the durable state of a bounded backfill job. Every run of the `backfill` command (`go run ./cmd/backfill --from-ledger N --to-ledger M` from `indexer/`) records a row in `backfill_jobs`, updated as events are applied. Requires a bearer token. The endpoint only reads: it never launches, resumes or retries a job.

```json
{
  "id": 3,
  "from_ledger": 101,
  "to_ledger": 200,
  "current_ledger": 150,
  "progress": 0.5,
  "status": "running",
  "completed": false,
  "last_error": null,
  "started_at": "2026-01-02T03:04:05Z",
  "updated_at": "2026-01-02T03:05:00Z",
  "completed_at": null
}
```

`status` is `running`, `completed` or `failed`. `last_error` holds the (truncated) error of a failed run. `400` is returned for a non-positive or non-numeric id, `401` without a valid token and `404` for an unknown job.

## GET /pool/snapshots

Returns historical pool snapshots used for charts and trend analysis. No JWT required.

**Response:**

```json
[
  {
    "timestamp": 1748000000,
    "utilizationRateBps": 7500,
    "totalYieldDistributed": "15000000000000"
  }
]
```
