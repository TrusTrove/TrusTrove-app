-- Opt-in per-subscription ordered delivery (#1267) and destination ownership
-- challenge (#1268).
--
-- ordered_delivery: when TRUE the delivery worker only claims the oldest
-- pending delivery of the subscription, so retries keep indexed order.
-- challenge_token: random secret sent only to the destination URL.
-- verified_at: set once the destination echoed the challenge; unverified
-- subscriptions receive no deliveries.
ALTER TABLE webhook_subscriptions
    ADD COLUMN IF NOT EXISTS ordered_delivery BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE webhook_subscriptions
    ADD COLUMN IF NOT EXISTS challenge_token TEXT NOT NULL
    DEFAULT replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '');

ALTER TABLE webhook_subscriptions
    ADD COLUMN IF NOT EXISTS verified_at TIMESTAMP;

-- Subscriptions that already exist were accepted before the challenge existed;
-- keep them delivering.
UPDATE webhook_subscriptions SET verified_at = created_at WHERE verified_at IS NULL;

CREATE INDEX IF NOT EXISTS webhook_deliveries_ordered_idx
    ON webhook_deliveries (subscription_id, id) WHERE status = 'pending';
