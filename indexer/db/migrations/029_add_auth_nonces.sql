-- Shared SEP-10 challenge nonce store (issue #1432). Keeping nonces in
-- Postgres lets several API instances behind a load balancer issue and redeem
-- the same challenge, and keeps challenges valid across restarts.
CREATE TABLE IF NOT EXISTS auth_nonces (
    nonce      TEXT PRIMARY KEY,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_auth_nonces_expires_at ON auth_nonces (expires_at);
