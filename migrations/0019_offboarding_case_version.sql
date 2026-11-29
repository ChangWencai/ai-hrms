ALTER TABLE offboarding_cases
    ADD COLUMN version BIGINT UNSIGNED NOT NULL DEFAULT 1 AFTER checklist_snapshot_json;
