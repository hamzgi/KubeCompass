#!/usr/bin/env bash
# Uses disposable credentials, containers and volumes. Never run against real data.
set -euo pipefail
: "${KUBECOMPASS_API_IMAGE:?Set KUBECOMPASS_API_IMAGE}"
: "${KUBECOMPASS_WEB_IMAGE:?Set KUBECOMPASS_WEB_IMAGE}"

tmp_dir=$(mktemp -d)
project="kc-tls-test-$$"
export KUBECOMPASS_DB_PASSWORD_FILE="$tmp_dir/db-password"
export KUBECOMPASS_DATABASE_URL_FILE="$tmp_dir/database-url"
export KUBECOMPASS_GITHUB_CLIENT_SECRET_FILE="$tmp_dir/github-secret"
export KUBECOMPASS_GITHUB_CLIENT_ID=ci-only-client
compose() { docker compose -p "$project" -f compose.central-tls-local.yaml "$@"; }
cleanup() {
  compose down --volumes --remove-orphans || true
  sudo rm -f -- "$tmp_dir/db-password" "$tmp_dir/database-url" "$tmp_dir/github-secret" "$tmp_dir/root.crt" "$tmp_dir/login.headers"
  rmdir -- "$tmp_dir" || true
}
trap cleanup EXIT

umask 077
printf '%s' 'ci-only-password' > "$KUBECOMPASS_DB_PASSWORD_FILE"
printf '%s' 'postgres://kubecompass:ci-only-password@db:5432/kubecompass?sslmode=disable' > "$KUBECOMPASS_DATABASE_URL_FILE"
printf '%s' 'ci-only-github-secret' > "$KUBECOMPASS_GITHUB_CLIENT_SECRET_FILE"
db_uid=$(docker run --rm --entrypoint id postgres:17.6 -u postgres)
[[ "$db_uid" =~ ^[0-9]+$ ]]
sudo chown "$db_uid" "$KUBECOMPASS_DB_PASSWORD_FILE"
sudo chown 10001:10001 "$KUBECOMPASS_DATABASE_URL_FILE" "$KUBECOMPASS_GITHUB_CLIENT_SECRET_FILE"

compose up -d --pull missing
for attempt in $(seq 1 30); do
  if compose cp proxy:/data/caddy/pki/authorities/local/root.crt "$tmp_dir/root.crt" 2>/dev/null; then
    break
  fi
  sleep 1
done
test -s "$tmp_dir/root.crt"
base=https://localhost:18443
curl --retry 30 --retry-delay 1 --retry-all-errors --max-time 5 --cacert "$tmp_dir/root.crt" -fsS "$base/" -o /dev/null
curl --cacert "$tmp_dir/root.crt" -fsS "$base/api/auth/session" | grep -F '"authenticated":false'
test "$(curl --cacert "$tmp_dir/root.crt" -sS -o /dev/null -w '%{http_code}' "$base/api/v1/workspaces")" = 401
test "$(curl --cacert "$tmp_dir/root.crt" -sS -o /dev/null -w '%{http_code}' "$base/api/v1/summary")" = 404
test "$(curl --cacert "$tmp_dir/root.crt" -sS -o /dev/null -w '%{http_code}' -X POST -H 'Origin: https://other.example' "$base/api/auth/logout")" = 403
curl --cacert "$tmp_dir/root.crt" -sS -o /dev/null -D "$tmp_dir/login.headers" "$base/api/auth/github"
grep -i '^set-cookie: kubecompass_oauth_state=.*HttpOnly; Secure; SameSite=Lax' "$tmp_dir/login.headers" > /dev/null
api=$(compose ps -q api)
db=$(compose ps -q db)
for container in "$api" "$db"; do
  test "$(docker inspect --format '{{len .HostConfig.PortBindings}}' "$container")" = 0
done
if docker inspect --format '{{json .Config.Env}}' "$api" | grep -E 'ci-only-password|ci-only-github-secret'; then
  echo 'Test secret unexpectedly appeared in container environment' >&2
  exit 1
fi
echo 'Local HTTPS, secret files and access checks passed.'
