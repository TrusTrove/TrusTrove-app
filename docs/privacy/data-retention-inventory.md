# Privacy and data-retention inventory

This page lists what TrusTrove stores about wallet addresses, invoices and
webhooks, where it is stored, who controls it, how long it is kept, and what
cannot be deleted. It describes the code in this repository; a deployment that
adds its own logging, analytics or backups must extend it.

**Summary**

- Everything on-chain is public and permanent. TrusTrove cannot delete it.
- The indexer stores a _copy_ of public on-chain data plus webhook data that
  integrators supply. The indexer has **no automatic retention job**: rows stay
  until an operator deletes them.
- The web app keeps preferences and drafts in the browser only. Users can wipe
  them from **Settings → Clear All Local Data**.
- Invoice documents are never stored. Only a SHA-256 hash of the document is.

Terms: _Owner_ is who can change or remove the data. _Deletion constraint_ is
what prevents or limits removal.

## 1. On-chain (Stellar / Soroban contracts)

| Data                                                                                  | Where                                 | Owner                   | Retention | Deletion constraint                                                                                  |
| ------------------------------------------------------------------------------------- | ------------------------------------- | ----------------------- | --------- | ---------------------------------------------------------------------------------------------------- |
| Issuer and buyer wallet addresses, invoice id, face value, discount, due date, status | Invoice contract storage and events   | Network (public ledger) | Permanent | Immutable. Cannot be deleted or altered by TrusTrove or the user.                                    |
| LP wallet addresses, deposits, shares, yield                                          | Pool contract storage and events      | Network                 | Permanent | Immutable.                                                                                           |
| Registered issuer, buyer and agent addresses; attestation risk score, evidence hash   | Registry and agent-registry contracts | Network                 | Permanent | Immutable. Only the hash of evidence is on-chain, not the evidence.                                  |
| Document hash (if the issuer anchors one)                                             | Invoice contract                      | Network                 | Permanent | Immutable. A hash does not reveal the document, but anyone holding the document can confirm a match. |

Do not put personal data in invoice fields that are written on-chain.

## 2. Indexer database (PostgreSQL)

The indexer rebuilds its tables from on-chain events, so they hold copies of
the public data above plus the webhook data in section 3. **Owner:** the
operator of the indexer deployment. **Retention:** until deleted by the
operator; there is no scheduled purge. A backup keeps data for as long as the
database provider's backup policy does.

| Table                                                             | Personal / sensitive content                                                                         | Deletion constraint                                                                                                                                                                  |
| ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `invoices`                                                        | `issuer`, `buyer` wallet addresses, amounts, dates, status, attestation agent id and evidence hash   | Derived from the chain. Deleting a row is undone the next time the indexer replays that ledger range, so remove it only together with the checkpoint, or accept it returns.          |
| `parties`                                                         | Registered `address` (wallet), `role`, `verified` and `revoked` flags, and registry event timestamps | Same as `invoices`. Rebuilt from registry contract events (`issuer_registered`, `buyer_registered`, `profile_verified`, `profile_updated`, `address_revoked`, `address_reinstated`). |
| `events_log`                                                      | Raw event `data` (JSONB) including wallet addresses and `tx_hash`                                    | Same as `invoices`. Append-only by design; rows are the dedupe key (`event_id`).                                                                                                     |
| `invoice_document_hashes`                                         | SHA-256 of an invoice document, linked to an invoice id                                              | Hash only; the document itself is never sent to or stored by the indexer.                                                                                                            |
| `pool_snapshots`, `pool_snapshot_history`, `pool_daily_snapshots` | Aggregate pool totals only; no addresses                                                             | None. Aggregates.                                                                                                                                                                    |
| `indexer_checkpoint`, `indexer_ledger_ranges`                     | Ledger numbers only                                                                                  | None. Needed to resume indexing and to detect ledger gaps.                                                                                                                           |
| `backfill_jobs`                                                   | Ledger range, progress and a truncated error message of each backfill run; no addresses              | None. Operational history of backfill runs; rows may be deleted once the run is no longer of interest.                                                                               |
| `auth_nonces`                                                     | SEP-10 challenge nonces and expiry timestamps; no wallet addresses                                   | None. Consumed on use; expired rows are pruned on each challenge issue.                                                                                                              |

## 3. Webhook data (indexer database)

| Table                   | Content                                                                                                                                           | Owner                                                                 | Retention                                                    | Deletion constraint                                                                                                                                                                                                                                                                                                                |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- | ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `webhook_subscriptions` | `user_address` (wallet), `target_url`, event types, **signing secret**                                                                            | The subscribing wallet (via `DELETE /webhooks/{id}`) and the operator | Until the subscription is deleted                            | Deleting a subscription cascades to its deliveries. The signing secret is stored so the worker can sign deliveries; treat the table as secret material. `challenge_token` is the destination-ownership challenge: it is sent only to the destination URL, never returned by the API, and is meaningless once `verified_at` is set. |
| `webhook_deliveries`    | Full event `payload` (may include invoice parties and amounts), attempt counts, `last_status`, `last_response`, `last_error`                      | Operator                                                              | Kept after delivery for audit and replay; no automatic purge | Removed only by deleting the subscription or by an operator query. `last_response` stores the **receiver's** response body (truncated by the worker), which can contain data the receiver chose to return.                                                                                                                         |
| `webhook_endpoints`     | Legacy endpoint table from an early migration: `url`, `secret`, event types. No current code writes to it, but the table exists in every database | Operator                                                              | No automatic purge                                           | Treat `secret` as secret material; drop the rows if the table holds data from an old deployment.                                                                                                                                                                                                                                   |
| `webhook_audit_logs`    | Subscription id, `actor` (wallet address or operator id), action, timestamp                                                                       | Operator                                                              | No automatic purge                                           | Append-only audit trail; operators should keep it for as long as their own policy requires.                                                                                                                                                                                                                                        |

Payloads leave the system when delivered: once a receiver has a payload, its
retention is the receiver's responsibility and TrusTrove cannot recall it.

## 4. Logs and metrics

| Data                                 | Where                              | Content                                                                                                                                                                                             | Retention                                                                       | Owner    |
| ------------------------------------ | ---------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- | -------- |
| HTTP access log                      | Indexer stdout (structured `slog`) | Request id, method, **path**, status, bytes, duration. Paths can contain a wallet address (for example `/parties/{address}/history`). Request bodies and the `Authorization` header are not logged. | Set by the log platform (for example Render); not controlled by the application | Operator |
| Error log                            | Indexer stdout                     | Error text and request id; backend error detail is logged but never returned to clients                                                                                                             | Same as above                                                                   | Operator |
| Prometheus metrics (`/metrics`)      | In memory, scraped by the operator | Counters and histograms labelled by route template, not by raw path or address                                                                                                                      | Scraper's retention                                                             | Operator |
| Sentry (only if `SENTRY_DSN` is set) | Third party                        | Errors and stack traces                                                                                                                                                                             | Sentry project retention                                                        | Operator |

## 5. Browser storage (web app)

All of this stays in the user's browser (`localStorage`); none of it is sent to
the indexer. **Owner:** the user. **Retention:** until the user clears it or the
browser does. **Deletion:** Settings → Clear All Local Data removes every key
below, and so does clearing site data in the browser.

| Key                                                                      | Content                                                                                       | Per wallet |
| ------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------- | ---------- |
| `wallet-storage`                                                         | Selected role only. The connected address and the SEP-10 token are deliberately not persisted | No         |
| `trusttrove:theme`, `trusttrove:display`, `trusttrove_reduced_data_mode` | Appearance and display preferences                                                            | No         |
| `trusttrove:marketplace:filters`, `trusttrove:marketplace:presets`       | Saved marketplace filters and presets                                                         | No         |
| `trusttrove:onboarding-tour-seen`                                        | Whether the onboarding tour was shown                                                         | No         |
| `trusttrove_notifs_{address}`                                            | Notification history for that wallet                                                          | Yes        |
| `trusttrove_address_book_{address}`                                      | Local aliases the user gave to counterparty addresses                                         | Yes        |
| `trusttrove:watchlist:*`                                                 | Invoices the user is watching                                                                 | Yes        |
| Notification preferences and muted invoices                              | Per-wallet notification settings                                                              | Yes        |
| `invoice_draft_{address}`                                                | Unsaved invoice form values (can contain buyer address, amount, description)                  | Yes        |

## 6. Credentials in transit

The SEP-10 session token (JWT) is held in memory by the web app and sent as a
`Bearer` token; it expires after `JWT_EXPIRY_HOURS` (default 24). The indexer
does not store issued tokens.

## Requests to delete data

- **On-chain data:** cannot be deleted. Say so to the requester.
- **Indexer copy of public chain data:** an operator may delete rows, but they
  reappear on a ledger replay and the chain remains public.
- **Webhook subscription and its deliveries:** `DELETE /webhooks/{id}`.
- **Browser data:** Settings → Clear All Local Data.
- **Logs:** governed by the log platform's retention; ask the operator.

## Keeping this page accurate

`indexer/db/privacy_inventory_test.go` fails when a migration creates a table
that this page does not mention. Add the new table to section 2 or 3 (with its
owner, retention and deletion constraint) in the same change that adds the
migration.
