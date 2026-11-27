#!/usr/bin/env bash
# 备份 MySQL 业务库与对象存储目录，并记录迁移版本与校验值。
#
# 用法：
#   scripts/ops/backup.sh [输出目录]
#
# 备份产物（默认 .local/backups/<时间戳>/）：
#   hrms.sql        业务库一致性快照（--single-transaction）
#   object-store.tar 对象存储数据卷
#   manifest.txt    迁移文件列表、表数量、SHA-256 校验值
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$repo_root"

if [[ ! -f .env ]]; then
    echo "缺少 .env，请先运行 make init" >&2
    exit 1
fi
set -a
# shellcheck disable=SC1091
. ./.env
set +a

target_root="${1:-.local/backups}"
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
target="${target_root}/${stamp}"
mkdir -p "$target"

echo "备份到 $target"

# 一致性快照：不锁表，导出事务可见的静态视图。
docker compose exec -T mysql sh -c \
    'exec mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" --single-transaction --routines --triggers --set-gtid-purged=OFF hrms' \
    > "${target}/hrms.sql"

if [[ ! -s "${target}/hrms.sql" ]]; then
    echo "mysqldump 输出为空，备份失败" >&2
    exit 1
fi

# 对象存储与数据库必须成对恢复，因此一起备份。
if docker compose ps --status running --services 2>/dev/null | grep -qx object-store; then
    # exec instead of run: the SeaweedFS image entrypoint is weed, so run would
    # interpret tar as a subcommand.
    docker compose exec -T object-store tar -C /data -cf - . > "${target}/object-store.tar"
else
    echo "object-store 未运行，跳过对象存储备份" >&2
    : > "${target}/object-store.tar"
fi

{
    echo "created_at=${stamp}"
    echo "schema_tables=$(grep -c '^CREATE TABLE' docs/ai-native-hr/DATABASE_SCHEMA.sql)"
    echo "migrations=$(ls migrations/*.sql | tr '\n' ',' | sed 's/,$//')"
    echo "hrms_sha256=$(shasum -a 256 "${target}/hrms.sql" | awk '{print $1}')"
    echo "object_store_sha256=$(shasum -a 256 "${target}/object-store.tar" | awk '{print $1}')"
} > "${target}/manifest.txt"

echo "完成："
sed 's/^/  /' "${target}/manifest.txt"
