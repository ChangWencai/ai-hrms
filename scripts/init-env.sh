#!/bin/sh
set -eu
target=${1:-.env}
umask 077
tmp=$(mktemp "$target.XXXXXX")
trap 'rm -f "$tmp"' EXIT
if [ -e "$target" ]; then
    cat "$target" >"$tmp"
    if [ -s "$target" ] && [ "$(tail -c 1 "$target" | wc -l | tr -d ' ')" = 0 ]; then
        printf '\n' >>"$tmp"
    fi
fi
for key in MYSQL_ROOT_PASSWORD HR_API_PASSWORD HR_WORKER_PASSWORD REDIS_PASSWORD NATS_TOKEN QDRANT_API_KEY S3_ACCESS_KEY S3_SECRET_KEY; do
    if grep -q "^$key=" "$tmp"; then
        continue
    fi
    value=$(openssl rand -hex 24)
    if [ "$key" = NATS_TOKEN ]; then
        value="token-$value"
    fi
    printf '%s=%s\n' "$key" "$value" >>"$tmp"
done
# Application key material: base64 encoded 32-byte keys for token signing,
# field encryption and deterministic lookup hashes.
for key in HR_JWT_SIGNING_KEY HR_ENCRYPTION_KEY HR_LOOKUP_HMAC_KEY; do
    if grep -q "^$key=" "$tmp"; then
        continue
    fi
    printf '%s=%s\n' "$key" "$(openssl rand -base64 32)" >>"$tmp"
done
if ! grep -q '^HR_DEV_VERIFICATION_CODE=' "$tmp"; then
    printf 'HR_DEV_VERIFICATION_CODE=%s\n' "$(openssl rand -hex 4)" >>"$tmp"
fi
if ! grep -q '^HR_DEV_MAILBOX=' "$tmp"; then
    printf 'HR_DEV_MAILBOX=1\n' >>"$tmp"
fi
if ! grep -q '^HR_SQLITE_PATH=' "$tmp"; then
    printf 'HR_SQLITE_PATH=.local/hrms.db\n' >>"$tmp"
fi
grep -q '^HR_MYSQL_PORT=' "$tmp" || printf 'HR_MYSQL_PORT=13306\n' >>"$tmp"
grep -q '^HR_HTTP_ADDR=' "$tmp" || printf 'HR_HTTP_ADDR=127.0.0.1:18080\n' >>"$tmp"
grep -q '^HR_WORKER_HTTP_ADDR=' "$tmp" || printf 'HR_WORKER_HTTP_ADDR=127.0.0.1:18081\n' >>"$tmp"
grep -q '^HR_METRICS_ENABLED=' "$tmp" || printf 'HR_METRICS_ENABLED=true\n' >>"$tmp"
grep -q '^HR_METRICS_ADDR=' "$tmp" || printf 'HR_METRICS_ADDR=127.0.0.1:16060\n' >>"$tmp"
grep -q '^HR_SERVICE_MODE=' "$tmp" || printf 'HR_SERVICE_MODE=dev\n' >>"$tmp"
# Snowflake node ids must differ per process or primary keys can collide.
grep -q '^HR_NODE_ID=' "$tmp" || printf 'HR_NODE_ID=1\n' >>"$tmp"
grep -q '^HR_WORKER_NODE_ID=' "$tmp" || printf 'HR_WORKER_NODE_ID=2\n' >>"$tmp"
chmod 600 "$tmp"
mv "$tmp" "$target"