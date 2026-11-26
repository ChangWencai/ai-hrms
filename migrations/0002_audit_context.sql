-- Apply once after DATABASE_SCHEMA.sql V1.2. Existing audit rows remain valid.
ALTER TABLE audit_events
    ADD COLUMN policy_version VARCHAR(64) NULL,
    ADD COLUMN ai_run_id BIGINT UNSIGNED NULL,
    ADD COLUMN ai_tool_invocation_id BIGINT UNSIGNED NULL,
    ADD KEY idx_audit_run (tenant_id, ai_run_id, occurred_at);
