# TrusTrove Go Indexer & API

## Endpoints

- `GET /health` - Liveness check independent of database or lag.
- `GET /ready` - Readiness check evaluating configurable maximum ledger lag (`MAX_LEDGER_LAG` and `SUSTAINED_LAG_WINDOW`). Returns 503 unavailable after sustained breach.
