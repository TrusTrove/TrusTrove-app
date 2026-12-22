# TrusTrove Indexer API Documentation

The OpenAPI 3.0 specification for the Go indexer/API lives in [`indexer.yaml`](./indexer.yaml).

## Routes covered

| Method | Path                        | Auth | Description                                           |
| ------ | --------------------------- | ---- | ----------------------------------------------------- |
| GET    | `/health`                   | None | Health check                                          |
| GET    | `/ready`                    | None | Readiness check (fails on sustained ledger lag)       |
| GET    | `/ledger-gaps`              | None | Gaps in indexed ledger ranges                         |
| GET    | `/metrics`                  | None | Prometheus metrics                                    |
| GET    | `/auth`                     | None | Create SEP-10 challenge                               |
| POST   | `/auth`                     | None | Exchange signed challenge for JWT                     |
| GET    | `/auth/session`             | JWT  | Introspect the current token (subject, iat, expiry)   |
| GET    | `/stats`                    | None | Protocol statistics                                   |
| GET    | `/events`                   | None | List indexed Soroban events (optional `issuer` scope) |
| GET    | `/invoices`                 | None | List invoices (paginated)                             |
| POST   | `/invoices`                 | JWT  | Create invoice                                        |
| GET    | `/invoices/{id}`            | None | Get invoice by ID                                     |
| GET    | `/pool/stats`               | None | Liquidity pool statistics                             |
| GET    | `/pool/exposure/by-issuer`  | None | Active pool exposure by issuer                        |
| GET    | `/pool/exposure-by-issuer`  | None | Deprecated alias of `/pool/exposure/by-issuer`        |
| GET    | `/pool/snapshots`           | None | Historical pool snapshots                             |
| GET    | `/pool/position/{address}`  | None | LP position by address                                |
| POST   | `/webhooks`                 | JWT  | Create webhook subscription                           |
| GET    | `/webhooks`                 | JWT  | List webhook subscriptions                            |
| GET    | `/webhooks/{id}/deliveries` | JWT  | List delivery attempts for a webhook subscription     |
| DELETE | `/webhooks/{id}`            | JWT  | Delete webhook subscription                           |
| POST   | `/webhooks/{id}/pause`      | JWT  | Pause webhook subscription                            |
| POST   | `/webhooks/{id}/resume`     | JWT  | Resume webhook subscription                           |
| GET    | `/webhooks/event-types`     | None | Preview webhook event types and sample payloads       |

## Linting

Validate the spec with [Redocly CLI](https://redocly.com/docs/cli/):

```bash
npx @redocly/cli lint docs/openapi/indexer.yaml
```

## Route coverage test

Verify every registered route appears in the spec:

```bash
cd indexer && go test ./api -run TestOpenAPISpecCoversRouterRoutes -v
```

Use any OpenAPI-compatible viewer, such as Swagger UI, Redoc, or Stoplight, to preview the API contract locally.
