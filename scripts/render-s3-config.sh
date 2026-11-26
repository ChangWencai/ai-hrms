#!/bin/sh
set -eu
: "${S3_ACCESS_KEY:?Run make init first}"
: "${S3_SECRET_KEY:?Run make init first}"
case "$S3_ACCESS_KEY:$S3_SECRET_KEY" in
	*[!a-f0-9:]*|'') printf 'S3 credentials must contain only lowercase hexadecimal characters\n' >&2; exit 1 ;;
esac
[ ${#S3_ACCESS_KEY} -ge 20 ] || exit 1
[ ${#S3_SECRET_KEY} -ge 40 ] || exit 1
mkdir -p .local
chmod 700 .local
umask 077
tmp=$(mktemp .local/s3.json.XXXXXX)
trap 'rm -f "$tmp"' EXIT
printf '{"identities":[{"name":"hr-local","credentials":[{"accessKey":"%s","secretKey":"%s"}],"actions":["Admin","Read","Write","List"]}]}\n' "$S3_ACCESS_KEY" "$S3_SECRET_KEY" >"$tmp"
mv "$tmp" .local/s3.json
