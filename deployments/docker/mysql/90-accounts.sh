#!/usr/bin/env bash
# Executed by the official MySQL entrypoint after schema and migrations.
set -euo pipefail
for password in "$HR_API_PASSWORD" "$HR_WORKER_PASSWORD"; do
    [[ "$password" =~ ^[a-f0-9]{48}$ ]] || exit 1
done
# Both application roles operate on every tenant-owned table (DML only). Schema
# changes are applied by the baseline and the ordered migrations as root, so the
# runtime accounts hold no DDL privileges.
MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql --protocol=socket -uroot <<SQL
CREATE USER 'hr_api'@'%' IDENTIFIED BY '${HR_API_PASSWORD}';
CREATE USER 'hr_worker'@'%' IDENTIFIED BY '${HR_WORKER_PASSWORD}';
GRANT SELECT, INSERT, UPDATE, DELETE ON hrms.* TO 'hr_api'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE ON hrms.* TO 'hr_worker'@'%';
FLUSH PRIVILEGES;
SQL
