-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002-0009.
-- Generic API idempotency needs the first response so a retried request can
-- replay it verbatim. The baseline record only stored a reference, which cannot
-- be replayed without domain-specific logic.
ALTER TABLE idempotency_records
    ADD COLUMN response_body MEDIUMBLOB NULL AFTER response_ref_id,
    ADD COLUMN response_content_type VARCHAR(64) NULL AFTER response_body;
