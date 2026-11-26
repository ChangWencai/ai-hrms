#!/usr/bin/env bash
# Executed by the official MySQL entrypoint after schema and migrations.
set -euo pipefail
for password in "$HR_API_PASSWORD" "$HR_WORKER_PASSWORD"; do
    [[ "$password" =~ ^[a-f0-9]{48}$ ]] || exit 1
done
MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql --protocol=socket -uroot <<SQL
CREATE USER 'hr_api'@'%' IDENTIFIED BY '${HR_API_PASSWORD}';
CREATE USER 'hr_worker'@'%' IDENTIFIED BY '${HR_WORKER_PASSWORD}';
GRANT SELECT (tenant_id,id,user_id,status) ON hrms.tenant_memberships TO 'hr_api'@'%';
GRANT SELECT (tenant_id,id,recipient_membership_id,read_at), UPDATE (read_at) ON hrms.notifications TO 'hr_api'@'%';
GRANT INSERT ON hrms.audit_events TO 'hr_api'@'%';
GRANT SELECT (tenant_id,published_at) ON hrms.outbox_events TO 'hr_worker'@'%';
SQL
