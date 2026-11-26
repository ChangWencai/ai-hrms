-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002-0006.
-- Document ACL replacements bump acl_version so cached or in-flight citations can
-- be invalidated immediately, as required by the knowledge design.
ALTER TABLE knowledge_documents
    ADD COLUMN acl_version BIGINT UNSIGNED NOT NULL DEFAULT 1 AFTER archived_at;
