# Privacy and Data Retention Inventory

This document provides a comprehensive inventory of data stored across on-chain contracts, indexers, browser storage, and application logs. It details ownership, retention periods, deletion constraints, and coverage of expected paths, edge boundaries, and public commands/endpoints.

## 1. Storage Tiers & Data Inventory

| Tier | Data Stored | Owner | Retention Period | Deletion Constraints |
| :--- | :--- | :--- | :--- | :--- |
| **On-Chain** | Wallet addresses, invoice metadata hashes, payment amounts, status flags | Smart Contract (Immutable) | Permanent / Indefinite | Immutability prevents deletion; historical state remains on ledger. |
| **Indexer** | Indexed invoice payloads, buyer/seller mapping, webhook delivery status, event logs | Protocol Operator | 90 days active, 1 year archive | Purged after archive window unless subject to legal hold. |
| **Browser Storage** | LocalStorage/SessionStorage session tokens, UI preferences, temporary form state | End User / Client App | Session duration or manual clear | Cleared via browser settings or explicit logout/clear action. |
| **Application Logs** | HTTP request paths, IP addresses, error stack traces, webhook payload dumps | Infrastructure Operator | 30 days | Rotated and permanently purged automatically by log shipping policies. |

## 2. Expected Path & Boundary Coverage

### Expected Path
- **Data Ingestion:** Standard user creates an invoice via the frontend UI. Wallet signature is validated on-chain, transaction is indexed by the backend indexer within blocks, and logs capture the successful request.
- **Data Retention & Expiry:** Indexer retains operational invoice records for the active window before shifting to the archive bucket, followed by automatic purging.

### Boundary Conditions & Error Paths
- **Empty / Missing Data:** If a user submits an invoice form with empty required fields, client-side browser storage does not retain incomplete state beyond transient session memory, and no sensitive payload is logged or indexed.
- **Invalid Input / Malformed Payloads:** Malformed requests to the Indexer API return an immediate `400 Bad Request`. These error payloads are stripped of sensitive values and retained in logs only for debugging within the 30-day log rotation window.
- **Permission Boundary / Unauthorized Access:** Requests lacking valid authentication headers or attempting to access restricted tenant data return `401 Unauthorized` or `403 Forbidden`. Unauthorized access attempts record the IP and timestamp in infrastructure logs but store no application-level state.

## 3. Public Commands, Endpoints & User Interactions

- **CLI Commands:**
  - `trusttrove privacy:export`: Generates a portable JSON export of all locally cached browser storage and indexed user records associated with the authenticated wallet address.
  - `trusttrove privacy:purge`: Triggers an immediate wipe of local browser storage and requests an archival deletion flag for non-on-chain indexer records.
- **Indexer API Endpoints:**
  - `POST /api/v1/privacy/request-deletion`: Submits a formal data deletion request for off-chain indexer records. Validates ownership via cryptographic wallet signature.
- **User Interactions:**
  - Users can clear cached browser state at any time via the Settings panel, triggering immediate local storage clearance without impacting immutable on-chain records.
