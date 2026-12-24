# TrusTrove Indexer API Documentation

The OpenAPI 3.0 specification for the Go indexer/API lives in [`indexer.yaml`](./indexer.yaml).

## Routes covered

| Method | Path                        | Auth | Description                                            |
| ------ | --------------------------- | ---- | ------------------------------------------------------ |
| GET    | `/health`                   | None | Health check                                           |
| GET    | `/ready`                    | None | Readiness check (fails on sustained ledger lag)        |
| GET    | `/ledger-gaps`              | None | Gaps in indexed ledger ranges                          |
| GET    | `/metrics`                  | None | Prometheus metrics                                     |
| GET    | `/auth`                     | None | Create SEP-10 challenge                                |
| POST   | `/auth`                     | None | Exchange signed challenge for JWT                      |
| GET    | `/auth/session`             | JWT  | Introspect the current token (subject, iat, expiry)    |
| GET    | `/stats`                    | None | Protocol statistics                                    |
| GET    | `/events`                   | None | List indexed Soroban events (optional `issuer` scope)  |
| GET    | `/invoices`                 | None | List invoices (paginated)                              |
| POST   | `/invoices`                 | JWT  | Create invoice                                         |
| GET    | `/invoices/{id}`            | None | Get invoice by ID                                      |
| GET    | `/pool/stats`               | None | Liquidity pool statistics                              |
| GET    | `/pool/exposure/by-issuer`  | None | Active pool exposure by issuer                         |
| GET    | `/pool/exposure-by-issuer`  | None | Deprecated alias of `/pool/exposure/by-issuer`         |
| GET    | `/pool/snapshots`           | None | Historical pool snapshots                              |
| GET    | `/pool/position/{address}`  | None | LP position by address                                 |
| POST   | `/webhooks`                 | JWT  | Create webhook subscription                            |
| GET    | `/webhooks`                 | JWT  | List webhook subscriptions                             |
| GET    | `/webhooks/{id}/deliveries` | JWT  | List delivery attempts for a webhook subscription      |
| DELETE | `/webhooks/{id}`            | JWT  | Delete webhook subscription                            |
| POST   | `/webhooks/{id}/pause`      | JWT  | Pause webhook subscription                             |
| POST   | `/webhooks/{id}/resume`     | JWT  | Resume webhook subscription                            |
| POST   | `/webhooks/{id}/verify`     | JWT  | Prove ownership of the webhook destination (challenge) |
| GET    | `/webhooks/event-types`     | None | Preview webhook event types and sample payloads        |

## Webhook options

- **Destination ownership (#1268).** A new subscription is unverified and gets
  no deliveries. Call `POST /webhooks/{id}/verify`: the indexer sends a random
  challenge to the destination URL and the destination must echo it as
  `{"challenge": "<token>"}` with a 2xx status. The token is never returned by
  the API.
- **Ordered delivery (#1267).** Create the subscription with
  `"ordered_delivery": true` to receive its events one at a time in indexed
  order. A failing delivery is retried before later ones are attempted; other
  subscriptions are not affected.

## Request ids on errors (#1255)

Every error response (status 400 and above) carries the request id that appears
in the structured logs, in the `X-Request-Id` header. JSON error bodies also
contain a `request_id` member, including the 500 returned after a recovered
panic. Plain-text errors keep their text body unless the client sends
`Accept: application/json`, in which case they are returned as the
`ErrorEnvelope`.

## Per-route metrics (#1256)

`GET /metrics` exposes `trustrove_http_route_request_duration_seconds`, a
histogram labelled by `method`, the matched route template (`route`, for
example `/invoices/{id}`, or `unmatched`) and `status`. Raw paths are never
used as labels.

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
