# Ledger Gaps and Backfill Indexer Documentation

## Overview
The indexer tracks processed ledger ranges to ensure complete historical coverage of on-chain events. When a range of ledgers is skipped or missing, the indexer records a gap.

## Endpoints

### `GET /gaps`
Returns the current gap count and a list of detected ledger gap intervals.
- **Authentication**: None required.
- **Response**: JSON object containing `gapCount` (integer) and `gaps` (array of objects with `fromLedger` and `toLedger`).

### `POST /gaps?from_ledger=X&to_ledger=Y`
Clears a ledger gap by recording the successfully backfilled range between `from_ledger` and `to_ledger`.
- **Authentication**: Bearer token (JWT) required.
- **Query Parameters**:
  - `from_ledger` (int64, required): Start of backfilled ledger range.
  - `to_ledger` (int64, required): End of backfilled ledger range.
- **Response**: `200 OK` on success.
