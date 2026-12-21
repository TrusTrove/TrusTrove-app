# TrusTrove Indexer & API

## Operator Diagnostics Endpoint

The indexer provides an operator-only diagnostics endpoint at `GET /diagnostics`.

### Authentication

Access requires either:
- A bearer token with an operator role (`role: operator` in JWT claims).
- An `X-Operator-Key` header matching the configured operator secret (`OPERATOR_KEY`).

### Response Payload

Returns component statuses, the last processed ledger, and queue age:

```json
{
  "database": "HEALTHY",
  "rpc": "HEALTHY",
  "listener": "HEALTHY",
  "last_ledger": 123456,
  "queue_age_seconds": 0
}
```
