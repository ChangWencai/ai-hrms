-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002-0008.
-- ESS-004 证明申请: employees request employment certificates (for example a
-- proof of employment) and HR issues them with a certificate number, validity
-- window and an audit trail. The table is appended to the baseline schema as
-- well so fresh installs and existing databases converge.
CREATE TABLE IF NOT EXISTS certificate_requests (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    certificate_type VARCHAR(48) NOT NULL,
    purpose_ciphertext VARBINARY(2048) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'submitted',
    issued_no VARCHAR(64) NULL,
    issued_at DATETIME(3) NULL,
    issued_by_membership_id BIGINT UNSIGNED NULL,
    valid_from DATE NULL,
    valid_to DATE NULL,
    rejected_reason_ciphertext VARBINARY(2048) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_certificate_requests_employment (tenant_id, employment_id, created_at),
    KEY idx_certificate_requests_status (tenant_id, status, created_at),
    UNIQUE KEY uq_certificate_issued_no (tenant_id, issued_no),
    CONSTRAINT fk_certificate_requests_employment FOREIGN KEY (tenant_id, employment_id) REFERENCES employments (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
