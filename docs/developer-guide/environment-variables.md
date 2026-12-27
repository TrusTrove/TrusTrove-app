# Environment Variables

| Variable                                 | Where needed       | Description                                                                                 | Example                                              |
| ---------------------------------------- | ------------------ | ------------------------------------------------------------------------------------------- | ---------------------------------------------------- |
| `NEXT_PUBLIC_STELLAR_NETWORK`            | Frontend + Backend | Network name                                                                                | `testnet`                                            |
| `NEXT_PUBLIC_HORIZON_URL`                | Frontend + Backend | Horizon REST API endpoint                                                                   | `https://horizon-testnet.stellar.org`                |
| `NEXT_PUBLIC_SOROBAN_RPC_URL`            | Frontend + Backend | Soroban RPC endpoint                                                                        | `https://soroban-testnet.stellar.org`                |
| `NEXT_PUBLIC_NETWORK_PASSPHRASE`         | Frontend + Backend | Stellar network passphrase                                                                  | `Test SDF Network ; September 2015`                  |
| `NEXT_PUBLIC_REGISTRY_CONTRACT_ID`       | Frontend + Backend | Deployed registry contract address                                                          | `CABG...`                                            |
| `NEXT_PUBLIC_INVOICE_CONTRACT_ID`        | Frontend + Backend | Deployed invoice contract address                                                           | `CA4O...`                                            |
| `NEXT_PUBLIC_ESCROW_CONTRACT_ID`         | Frontend + Backend | Deployed escrow contract address                                                            | `CAJW...`                                            |
| `NEXT_PUBLIC_POOL_CONTRACT_ID`           | Frontend + Backend | Deployed pool contract address                                                              | `CAKE...`                                            |
| `NEXT_PUBLIC_AGENT_REGISTRY_CONTRACT_ID` | Frontend + SDK     | Deployed agent-registry contract address                                                    | `CABC...`                                            |
| `NEXT_PUBLIC_USDC_ISSUER`                | Frontend + Backend | USDC issuer on Stellar testnet                                                              | `GBBD...`                                            |
| `NEXT_PUBLIC_USDC_ASSET_CODE`            | Frontend + Backend | USDC asset code                                                                             | `USDC`                                               |
| `NEXT_PUBLIC_API_BASE_URL`               | Frontend only      | Indexer API base URL                                                                        | `http://localhost:8080`                              |
| `NEXT_PUBLIC_APP_URL`                    | Frontend only      | Canonical public app URL                                                                    | `http://localhost:3000`                              |
| `CSP_ENFORCE`                            | Frontend only      | Enforce the CSP (default: report-only)                                                      | `true`                                               |
| `STELLAR_NETWORK`                        | Backend only       | Network name                                                                                | `testnet`                                            |
| `HORIZON_URL`                            | Backend only       | Horizon REST API endpoint                                                                   | `https://horizon-testnet.stellar.org`                |
| `SOROBAN_RPC_URL`                        | Backend only       | Soroban RPC endpoint                                                                        | `https://soroban-testnet.stellar.org`                |
| `NETWORK_PASSPHRASE`                     | Backend only       | Stellar network passphrase                                                                  | `Test SDF Network ; September 2015`                  |
| `REGISTRY_CONTRACT_ID`                   | Backend only       | Deployed registry contract address                                                          | `CABG...`                                            |
| `INVOICE_CONTRACT_ID`                    | Backend only       | Deployed invoice contract address                                                           | `CA4O...`                                            |
| `ESCROW_CONTRACT_ID`                     | Backend only       | Deployed escrow contract address                                                            | `CAJW...`                                            |
| `POOL_CONTRACT_ID`                       | Backend + CLI      | Deployed pool contract address                                                              | `CAKE...`                                            |
| `AGENT_REGISTRY_CONTRACT_ID`             | Examples / SDK     | Deployed agent-registry contract address                                                    | `CABC...`                                            |
| `USDC_ISSUER`                            | Backend only       | USDC issuer on Stellar testnet                                                              | `GBBD...`                                            |
| `USDC_ASSET_CODE`                        | Backend only       | USDC asset code                                                                             | `USDC`                                               |
| `DATABASE_URL`                           | Backend only       | Neon pooled connection string                                                               | `postgresql://user:pass@host/db?sslmode=require`     |
| `DATABASE_URL_UNPOOLED`                  | Backend only       | Neon direct connection string                                                               | `postgresql://user:pass@host/db?sslmode=require`     |
| `API_PORT`                               | Backend only       | Indexer HTTP port (fallback: `PORT`)                                                        | `8080`                                               |
| `INDEXER_POLL_INTERVAL_MS`               | Backend only       | Soroban event poll interval, 100-3600000 ms                                                 | `5000`                                               |
| `INDEXER_CONFIRMATION_DEPTH`             | Backend only       | Reorg buffer; ledgers behind tip (0=off)                                                    | `3`                                                  |
| `INDEXER_MAX_LEDGER_LAG`                 | Backend only       | Ledger lag that fails `/ready` once sustained (0=off)                                       | `100`                                                |
| `INDEXER_LAG_SUSTAIN_SECONDS`            | Backend only       | Seconds lag must stay above the max before `/ready` fails                                   | `60`                                                 |
| `APP_ENV`                                | Backend only       | Runtime environment; only `development`, `dev`, `test`, `local` may auto-generate secrets   | `development`                                        |
| `ALLOW_GENERATED_SECRETS`                | Backend only       | Set to `true` to allow generated `JWT_SECRET`/`SERVER_SEED` in non-development environments | `false`                                              |
| `JWT_SECRET`                             | Backend only       | Secret for JWT signing; at least 32 bytes outside development (`openssl rand -hex 32`)      | `openssl rand -hex 32`                               |
| `JWT_EXPIRY_HOURS`                       | Backend only       | JWT token expiry, 1-720 hours                                                               | `24`                                                 |
| `RATE_LIMIT_RPS`                         | Backend only       | Per-client rate limit, 1-100000 req/s                                                       | `10`                                                 |
| `ALLOWED_ORIGINS`                        | Backend only       | Allowed CORS origins for the indexer API                                                    | `https://trustrove.vercel.app,http://localhost:3000` |
| `TRUSTTROVE_PUBLIC_KEY`                  | CLI                | Stellar public key for CLI simulations                                                      | `GABC...`                                            |
| `TRUSTTROVE_POOL_CONTRACT_ID`            | CLI                | Pool contract ID override for CLI                                                           | `CAKE...`                                            |
| `TRUSTTROVE_RPC_URL`                     | CLI                | Soroban RPC URL override for CLI                                                            | `https://soroban-testnet.stellar.org`                |
| `TRUSTTROVE_NETWORK_PASSPHRASE`          | CLI                | Network passphrase override for CLI                                                         | `Test SDF Network ; September 2015`                  |
| `SIGNER_PUBLIC_KEY`                      | Examples           | Public key for `sdk-quickstart`                                                             | `GD4D...`                                            |
| `FRIENDBOT_URL`                          | Examples           | Friendbot URL for `sdk-quickstart`                                                          | `https://friendbot.stellar.org`                      |

> **Note:** `INDEXER_POLL_INTERVAL_MS` (100-3600000), `JWT_EXPIRY_HOURS` (1-720), `RATE_LIMIT_RPS` (1-100000) and `INVOICE_FEE_MARGIN_BPS` (0-10000) are validated at startup. A value that is not a whole number, or is outside the range, makes the indexer exit with an error naming the variable and the value; it is never silently replaced by the default. Leave the variable unset to use the default.

> **Note:** `JWT_SECRET` must be at least 32 bytes when `APP_ENV` is not a development environment (`development`, `dev`, `test`, `local`). Generate one with `openssl rand -hex 32`. Outside those development values, `JWT_SECRET` and `SERVER_SEED` are required; startup fails unless both are set or `ALLOW_GENERATED_SECRETS=true` is set explicitly.

> **Note:** At startup the indexer validates `REGISTRY_CONTRACT_ID`, `INVOICE_CONTRACT_ID`, `POOL_CONTRACT_ID` and `ESCROW_CONTRACT_ID` as Stellar contract IDs (`C...`), validates `USDC_ISSUER` as a Stellar account ID (`G...`), and checks that `NETWORK_PASSPHRASE` matches `STELLAR_NETWORK` for known networks (`testnet`, `mainnet`/`public`/`pubnet`, `futurenet`). Unknown networks are treated as custom and only log a warning. All problems are reported in one startup error.

> **Note:** `CSP_ENFORCE` is read by the web app's middleware at request time, so it takes effect on restart or redeploy without a rebuild. See [Security Headers](security-headers.md).

> **Note:** `AGENT_REGISTRY_CONTRACT_ID` is deployed from Underwrite's separate `underwrite-contract` repo, not from this monorepo.

> **Note:** Provider RPC URLs with embedded API keys are safe to use in `SOROBAN_RPC_URL`. Hosted Soroban RPC providers commonly authenticate via a key in the URL path or query string, and the indexer never echoes that URL to clients: transport errors from `CallSorobanRPC` are unwrapped to the operation name and underlying cause, and API handlers log backend errors server-side while responding with a generic message plus a request id (see issue #921).

## Source of truth

- **Local dev (backend):** Root `.env.local` (loaded by godotenv)
- **Local dev (frontend):** `apps/web/.env.local` (loaded by Next.js)
- **Production (backend):** Render dashboard → Environment Variables
- **Production (frontend):** Vercel dashboard → Environment Variables

## Database

The project uses **Neon Serverless Postgres** for the database. The connection string is managed via `neonctl`:

```bash
# Pull latest Neon env vars into .env.local
npx neonctl env pull
```

This updates `DATABASE_URL` and `DATABASE_URL_UNPOOLED` with the correct credentials. Never hardcode these in `.env` or commit them to git.
