-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002–0003.
-- Employee membership linking is validated by the IAM service through Employee RPC.
-- No cross-domain foreign key is created.
-- Before applying to an existing database, resolve rows returned by:
-- SELECT tenant_id, employee_id, COUNT(*) FROM tenant_memberships
-- WHERE employee_id IS NOT NULL GROUP BY tenant_id, employee_id HAVING COUNT(*) > 1;
ALTER TABLE tenant_invitations
    ADD COLUMN employee_id BIGINT UNSIGNED NULL AFTER id,
    ADD KEY idx_tenant_invitation_employee (tenant_id, employee_id, status);

-- A linked employee has one login membership per tenant. MySQL permits multiple
-- NULL employee_id values, so external users remain supported.
ALTER TABLE tenant_memberships
    ADD UNIQUE KEY uq_membership_employee (tenant_id, employee_id);
