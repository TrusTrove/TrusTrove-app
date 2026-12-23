-- Persist the envelope schema version next to the immutable serialized payload
-- when a webhook delivery is enqueued (issue #1266). Existing rows were all
-- produced by schema version 1.0.
ALTER TABLE webhook_deliveries
    ADD COLUMN IF NOT EXISTS event_version TEXT NOT NULL DEFAULT '1.0';
