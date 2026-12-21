ALTER TABLE webhook_subscriptions
    ADD COLUMN IF NOT EXISTS previous_signing_secret TEXT,
    ADD COLUMN IF NOT EXISTS previous_secret_expires_at TIMESTAMP;

CREATE INDEX IF NOT EXISTS webhook_subscriptions_previous_secret_expires_idx
    ON webhook_subscriptions (previous_secret_expires_at)
    WHERE previous_signing_secret IS NOT NULL;
