-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002-0007.
-- The lifecycle case models persist the safe workflow-start failure code used by
-- the retry-workflow-start actions, mirroring leave_applications.
ALTER TABLE onboarding_cases
    ADD COLUMN workflow_start_error_code VARCHAR(64) NULL AFTER workflow_instance_id;
ALTER TABLE probation_reviews
    ADD COLUMN workflow_start_error_code VARCHAR(64) NULL AFTER workflow_instance_id;
ALTER TABLE offboarding_cases
    ADD COLUMN workflow_start_error_code VARCHAR(64) NULL AFTER workflow_instance_id;
