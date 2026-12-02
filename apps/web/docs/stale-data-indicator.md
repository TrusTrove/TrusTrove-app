# Stale-Data Indicator

## Overview

On-chain actions can succeed before the indexer has processed them, so an
indexed view can briefly look inconsistent with the chain. Indexed views show an
`IndexedDataStatus` bar (built on the presentational `StaleDataIndicator`) so
users can tell how fresh the data is:

- **Marketplace** (`/marketplace`): invoice listings and pool liquidity.
- **LP portal** (`/lp`): pool overview and the connected LP position.

## What it shows

- **Last indexed ledger and time**: the ledger sequence and close time of the
  newest event the indexer has stored (read from `GET /events?limit=1`, polled
  every 30 seconds).
- **Stale state**: shown as "Data may be stale." when the newest indexed event
  is older than five minutes, or when the indexer cannot be reached. Otherwise
  the bar reads "Synced.".

## Manual refresh

The **Refresh** button re-reads indexer data only: it refetches the indexer
status and invalidates the view's React Query read queries (for example
`invoices` and `poolStats`). It never signs or resubmits a transaction.
