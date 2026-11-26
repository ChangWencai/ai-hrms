-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002-0005.
-- Leave applications need the safe workflow start reason code so blocked starts
-- can be recovered by an authorized administrator.
ALTER TABLE leave_applications
    ADD COLUMN workflow_start_error_code VARCHAR(64) NULL AFTER workflow_instance_id;
