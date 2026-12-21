# Privacy and Data-Retention Inventory

This document provides an exhaustive inventory of all data categories stored across the TrusTrove system—covering on-chain storage, the indexer database, browser storage, and application logs—along with their respective retention periods, data owners, and deletion constraints.

## 1. Overview

TrusTrove operates as a hybrid decentralized protocol on the Stellar network. Personal and financial data are partitioned between immutable public ledgers, an off-chain PostgreSQL database indexer, client-side browser storage, and operational logging pipelines.

| Storage Tier | Primary Data Types | Owner / Controller | Retention Period & Deletion Constraints |
| --- | --- | --- | --- |
| **On-Chain (Stellar / Soroban)** | Wallet addresses, invoice metadata, payment amounts, contract states | Immutable / Public | Permanent (immutable ledger history). Cannot be deleted or modified. |
| **Indexer Database (PostgreSQL)** | Indexed invoices, events, webhook subscriptions, delivery logs, authentication challenges | Indexer Operator | Retained per operational policy; auth challenges expire after 5 minutes; webhook delivery logs retained for 30 days. |
| **Browser Storage (LocalStorage / SessionStorage)** | UI preferences, wallet connection state, draft invoices, cached view filters | End User | Retained until cleared by user or session expires. User can purge via browser settings or UI actions. |
| **Operational Logs & Metrics** | API request logs, Prometheus metrics, error traces (Sentry) | System Operator | Rotated and purged automatically according to log retention policy (typically 14 to 30 days). |

---

## 2. Detailed Data Inventory

### A. On-Chain Storage (Stellar Ledgers & Soroban Smart Contracts)
- **Data Stored**: Public Stellar public keys (wallet addresses), invoice IDs, face values, discount basis points, status flags, funding amounts, repayment timestamps, and risk attestation records.
- **Owner**: Decentralized Protocol / Participating Users.
- **Retention Period**: Indefinite / Permanent.
- **Deletion Constraints**: Blockchain transactions and Soroban contract storage are cryptographically immutable. Once committed to a ledger, entries cannot be deleted, redacted, or overwritten.

### B. Indexer Database (PostgreSQL)
- **Data Stored**: 
  - `invoices`: Synced invoice states, issuer/buyer addresses, face values, timestamps.
  - `events`: Decoded Soroban event logs.
  - `webhooks` / `webhook_deliveries`: Subscriber endpoints, subscription secrets, retry states, and delivery response payloads.
  - `auth_challenges`: Temporary SEP-10 challenge transactions.
- **Owner**: Protocol Backend Operator.
- **Retention Period & Deletion Constraints":
  - *Auth Challenges*: Short-lived (5-minute TTL, automatically cleaned up).
  - *Webhook Deliveries*: Retained for 30 days post-delivery for operational debugging and retry tracking, then purged via scheduled cleanup jobs.
  - *Invoices & Events*: Retained indefinitely to maintain historical indexer responsiveness unless required to be scrubbed by data protection protocols.

### C. Browser Storage
- **Data Stored**: 
  - Local invoice drafts (`useInvoiceDraft`).
  - UI theme preferences, column visibility configurations, address book entries.
- **Owner**: End User (local to the user's browser profile).
- **Retention Period**: Persists until local storage is cleared by the user or explicit cache invalidation occurs.
- **Deletion Constraints**: Users have full control via browser storage inspection tools or application reset controls.

### D. Operational Logs & Monitoring
- **Data Stored**: HTTP request methods, paths, response codes, client IP addresses (unless anonymized), Prometheus metrics counters, Sentry crash reports.
- **Owner**: Infrastructure Operator.
- **Retention Period**: 14 days (Standard log aggregation window).
- **Deletion Constraints**: Automatically rotated and overwritten by the logging infrastructure.

---

## 3. Boundary Cases and Verification

### Expected Path
Queries against user-scoped records (e.g., webhook subscriptions or invoices filtered by issuer address) return explicitly authorized dataset payloads with correct retention metadata.

### Empty State / Boundary Handling
- When no records exist for a given retention query or deleted subscription ID, the API returns a standard empty collection (`{"data":[]}`).
- Unauthorized attempts to access or purge records belonging to another wallet or missing valid JWT authentication yield a `401 Unauthorized` or `404 Not Found` response, preventing unauthorized data enumeration.
