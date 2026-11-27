#!/usr/bin/env bash
# 从备份目录恢复 MySQL 业务库与对象存储。
#
# 用法：
#   scripts/ops/restore.sh <备份目录> [--database 目标库] [--yes]
#
# 默认恢复到配置库（hrms）。恢复到临时库可用于演练：
#   scripts/ops/restore.sh .local/backups/<时间戳> --database hrms_restore_check --yes
#
# 安全约定：
#   - 未传 --yes 时要求交互确认
#   - 恢复前校验 SQL 文件的 SHA-256 是否与备份清单一致
#   - 恢复到正式库前必须先停止 api 与 worker，避免恢复期间继续写入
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

backup_dir="${1:-}"
if [[ -n "$backup_dir" ]]; then
    shift
fi
database="${MYSQL_DATABASE:-hrms}"
assume_yes=0
while [[ $# -gt 0 ]]; do
    case "$1" in
        --database)
            database="$2"
            shift 2
            ;;
        --yes)
            assume_yes=1
            shift
            ;;
        *)
            echo "未知参数：$1" >&2
            exit 1
            ;;
    esac
done

if [[ -z "$backup_dir" || ! -f "${backup_dir}/hrms.sql" ]]; then
    echo "用法：scripts/ops/restore.sh <备份目录> [--database 目标库] [--yes]" >&2
    exit 1
fi

# 数据库名会拼进 SQL 语句，只接受标识符字符，避免注入。
if [[ ! "$database" =~ ^[A-Za-z0-9_]+$ ]]; then
    echo "数据库名只能包含字母、数字和下划线：$database" >&2
    exit 1
fi

# 校验备份完整性，损坏的备份不能用于恢复。
if [[ -f "${backup_dir}/manifest.txt" ]]; then
    expected="$(sed -n 's/^hrms_sha256=//p' "${backup_dir}/manifest.txt")"
    actual="$(shasum -a 256 "${backup_dir}/hrms.sql" | awk '{print $1}')"
    if [[ -n "$expected" && "$expected" != "$actual" ]]; then
        echo "备份校验失败：hrms.sql 的 SHA-256 不匹配" >&2
        exit 1
    fi
    echo "备份校验通过"
fi

if [[ "$assume_yes" -ne 1 ]]; then
    echo "将把 ${backup_dir}/hrms.sql 恢复到数据库 ${database}。"
    echo "恢复到正式库前请先停止 api 与 worker。"
    read -r -p "确认继续？(yes/NO) " answer
    if [[ "$answer" != "yes" ]]; then
        echo "已取消"
        exit 1
    fi
fi

# 建库语句通过标准输入传递，避免多层引号转义。
printf 'CREATE DATABASE IF NOT EXISTS %s CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;\n' "$database" |
    docker compose exec -T mysql sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD"'
docker compose exec -T mysql sh -c "exec mysql -uroot -p\"$MYSQL_ROOT_PASSWORD\" ${database}" <"${backup_dir}/hrms.sql"

echo "已恢复到数据库 ${database}"

if [[ -s "${backup_dir}/object-store.tar" ]] && [[ "$database" == "${MYSQL_DATABASE:-hrms}" ]]; then
    docker compose exec -T object-store tar -C /data -xf - <"${backup_dir}/object-store.tar"
    echo "已恢复对象存储"
fi

echo "恢复后请执行：make db-check && curl -fsS http://127.0.0.1:18080/readyz"
