-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002–0004.
-- Before applying to an existing database, resolve rows returned by:
-- SELECT tenant_id, id FROM job_assignments
-- WHERE assignment_type NOT IN ('primary', 'secondary', 'acting')
--    OR (assignment_type = 'primary') <> (is_primary = TRUE);
ALTER TABLE job_assignments
    ADD CONSTRAINT chk_job_assignments_primary_consistency CHECK (
        assignment_type IN ('primary', 'secondary', 'acting')
        AND (
            (assignment_type = 'primary' AND is_primary = TRUE)
            OR (assignment_type <> 'primary' AND is_primary = FALSE)
        )
    );
