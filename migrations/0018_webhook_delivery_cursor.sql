-- Publication time plus the outbox row ID gives a deterministic cursor, even
-- when multiple events were published within the same DATETIME(3) tick.
ALTER TABLE webhook_subscriptions
    ADD COLUMN last_published_at DATETIME(3) NULL AFTER last_event_at,
    ADD COLUMN last_outbox_id BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER last_published_at;

ALTER TABLE outbox_events
    ADD KEY idx_outbox_webhook_cursor (tenant_id, published_at, id);
