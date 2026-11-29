-- 外部系统集成:出站 Webhook 订阅(PRD P2)。
CREATE TABLE IF NOT EXISTS webhook_subscriptions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(128) NOT NULL,
    target_url VARCHAR(512) NOT NULL,
    secret_ciphertext VARBINARY(512) NULL,
    event_types_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    last_event_at DATETIME(3) NULL,
    last_status VARCHAR(24) NULL,
    last_error VARCHAR(512) NULL,
    last_delivered_at DATETIME(3) NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_webhook_subscriptions_status (tenant_id, status),
    CONSTRAINT fk_webhook_subscriptions_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
