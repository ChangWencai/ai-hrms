-- 绩效面谈记录:PRD PERF-005 要求支持面谈记录。
-- 一次评价可有多条面谈(如初谈、复谈),内容加密存储,保留历史不覆盖。
CREATE TABLE IF NOT EXISTS performance_interview_notes (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    review_id BIGINT UNSIGNED NOT NULL,
    interviewed_at DATE NOT NULL,
    interviewer_membership_id BIGINT UNSIGNED NOT NULL,
    summary_ciphertext VARBINARY(4096) NULL,
    agreements_ciphertext VARBINARY(4096) NULL,
    next_steps_ciphertext VARBINARY(4096) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_performance_interview_notes_review (tenant_id, review_id, interviewed_at),
    CONSTRAINT fk_performance_interview_notes_review FOREIGN KEY (tenant_id, review_id) REFERENCES performance_reviews (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
