-- An instance blocked before a workflow is published has no version yet.
-- Keep the foreign key for assigned versions and set it when the same instance resumes.
ALTER TABLE workflow_instances
    MODIFY COLUMN workflow_version_id BIGINT UNSIGNED NULL;
