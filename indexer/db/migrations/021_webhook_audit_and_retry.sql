CREATE TABLE IF NOT EXISTS webhook_audit_logs (
    id              BIGSERIAL PRIMARY KEY,
    subscription_id UUID NOT NULL,
    actor           TEXT NOT NULL,
    action          TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS webhook_audit_logs_subscription_idx
    ON webhook_audit_logs (subscription_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS webhook_audit_logs_actor_idx
    ON webhook_audit_logs (actor, created_at DESC, id DESC);

ALTER TABLE webhook_deliveries
    ADD COLUMN IF NOT EXISTS requeued_at TIMESTAMP;

CREATE INDEX IF NOT EXISTS webhook_deliveries_requeue_idx
    ON webhook_deliveries (subscription_id, status, requeued_at);
