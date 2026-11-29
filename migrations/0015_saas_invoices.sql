-- SaaS 账单(PRD 5.1 一级菜单「SaaS 管理:租户、套餐、订阅、账单、用量」)。
-- 账单按月生成,记录套餐费与 AI 用量费,不做记账凭证或总账(见 PRD 4.3 非目标)。
CREATE TABLE IF NOT EXISTS saas_invoices (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    invoice_no VARCHAR(64) NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'issued',
    plan_code VARCHAR(64) NULL,
    plan_amount_cents BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_runs BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_tokens BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_amount_cents BIGINT UNSIGNED NOT NULL DEFAULT 0,
    total_amount_cents BIGINT UNSIGNED NOT NULL DEFAULT 0,
    currency VARCHAR(8) NOT NULL DEFAULT 'CNY',
    issued_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    paid_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_saas_invoices_no (tenant_id, invoice_no),
    UNIQUE KEY uq_saas_invoices_period (tenant_id, period_start),
    KEY idx_saas_invoices_status (tenant_id, status, period_start),
    CONSTRAINT fk_saas_invoices_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
