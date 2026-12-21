# Auth Session Introspection

The indexer API provides an authentication session introspection endpoint (`GET /auth/session`) allowing clients and web applications to inspect an active authentication token without parsing or decoding untrusted claims locally.

## Endpoint

`GET /auth/session`

### Authentication

Requires a valid JSON Web Token (JWT) in the `Authorization` header using the Bearer scheme:

```http
Authorization: Bearer <jwt>
```

### Response

When the token is valid and unexpired, the endpoint returns HTTP `200 OK` with JSON containing the subject address, issued-at time, expiry time, and configured network passphrase:

```json
{
  "subject": "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
  "issued_at": 1711900800,
  "expiry": 1711987200,
  "network": "Test SDF Network ; September 2015"
}
```

### Error Responses

- **HTTP 401 Unauthorized**: Returned when the `Authorization` header is missing, malformed, expired, or contains an invalid signature.
