#!/usr/bin/env bash
#
# 备份恢复演练:验证 backup.sh 产出的备份**确实可以恢复**。
#
# 为什么需要这个:没验证过的备份等于没有备份。很多团队直到真出事才发现
# 备份是空的、或恢复脚本跑不通。本脚本把「恢复并校验」自动化。
#
# 用法: scripts/ops/verify-restore.sh
# 退出码: 0 表示恢复后表数量与源库一致。
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$repo_root"

if [[ ! -f .env ]]; then
    echo "缺少 .env,请先运行 make init" >&2
    exit 1
fi
set -a
# shellcheck disable=SC1091
. ./.env
set +a

COMPOSE="${COMPOSE:-docker compose}"
SERVICE="${SERVICE:-mysql}"
verify_db="hrms_restore_verify_$$"
workdir="$(mktemp -d -t hrms-verify-XXXXXX)"

cleanup() {
    rm -rf "$workdir"
    $COMPOSE exec -T "$SERVICE" sh -c \
        'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "DROP DATABASE IF EXISTS '"$verify_db"'"' >/dev/null 2>&1 || true
}
trap cleanup EXIT

mysql_root() {
    $COMPOSE exec -T "$SERVICE" sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD" "$@"' sh "$@"
}

echo "==> 1/4 备份当前数据库"
"$repo_root/scripts/ops/backup.sh" "$workdir/backups"

dump="$(find "$workdir/backups" -name 'hrms.sql' -type f | head -1)"
if [[ -z "$dump" || ! -s "$dump" ]]; then
    echo "未找到有效的 hrms.sql 备份文件" >&2
    exit 1
fi
echo "    备份大小: $(wc -c < "$dump") 字节"

echo "==> 2/4 创建临时库 $verify_db"
mysql_root -e "DROP DATABASE IF EXISTS \`$verify_db\`; CREATE DATABASE \`$verify_db\` CHARACTER SET utf8mb4;"

echo "==> 3/4 恢复到临时库"
$COMPOSE exec -T "$SERVICE" sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD" '"$verify_db" < "$dump"

echo "==> 4/4 比对表数量"
source_tables="$(mysql_root -N -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='hrms'" | tr -d '[:space:]')"
restored_tables="$(mysql_root -N -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='$verify_db'" | tr -d '[:space:]')"

echo "    源库表数: $source_tables | 恢复后表数: $restored_tables"
if [[ "$source_tables" != "$restored_tables" ]]; then
    echo "恢复后的表数量与源库不一致" >&2
    exit 1
fi
echo "恢复验证通过"
