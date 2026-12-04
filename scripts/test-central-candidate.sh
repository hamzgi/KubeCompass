#!/usr/bin/env bash
# Disposable, loopback-only candidate test. Never supply production secrets.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${KUBECOMPASS_API_IMAGE:?Set KUBECOMPASS_API_IMAGE}"
: "${KUBECOMPASS_WEB_IMAGE:?Set KUBECOMPASS_WEB_IMAGE}"

tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/kc-candidate-test.XXXXXXXX")
project="kc-candidate-$(basename "$tmp_dir" | tr '[:upper:].' '[:lower:]-')"
export KUBECOMPASS_DB_OWNER_PASSWORD_FILE="$tmp_dir/owner-password"
export KUBECOMPASS_DB_APP_PASSWORD_FILE="$tmp_dir/app-password"
export KUBECOMPASS_DB_OWNER_URL_FILE="$tmp_dir/owner-url"
export KUBECOMPASS_DB_APP_URL_FILE="$tmp_dir/app-url"
export KUBECOMPASS_GITHUB_CLIENT_SECRET_FILE="$tmp_dir/github-secret"
export KUBECOMPASS_GITHUB_CLIENT_ID=ci-only-client
export KUBECOMPASS_DOMAIN=localhost
export KUBECOMPASS_BIND_ADDRESS=127.0.0.1
export KUBECOMPASS_HTTP_PORT=18180
export KUBECOMPASS_HTTPS_PORT=18446
export KUBECOMPASS_PUBLIC_BASE_URL=https://localhost:18446
export KUBECOMPASS_CADDYFILE=./deploy/central/Caddyfile.local
compose() { docker compose -p "$project" -f compose.central-candidate.yaml "$@"; }
as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo "$@"; fi; }
cleanup() {
  compose down --volumes --remove-orphans || true
  as_root rm -f -- "$tmp_dir/owner-password" "$tmp_dir/app-password" "$tmp_dir/owner-url" "$tmp_dir/app-url" "$tmp_dir/github-secret" "$tmp_dir/root.crt" "$tmp_dir/login.headers"
  rmdir -- "$tmp_dir" || true
}
trap cleanup EXIT

umask 077
printf '%s' ci-only-owner-password > "$KUBECOMPASS_DB_OWNER_PASSWORD_FILE"
printf '%s' ci-only-app-password > "$KUBECOMPASS_DB_APP_PASSWORD_FILE"
printf '%s' 'postgres://kubecompass_owner:ci-only-owner-password@db:5432/kubecompass?sslmode=disable' > "$KUBECOMPASS_DB_OWNER_URL_FILE"
printf '%s' 'postgres://kubecompass_app:ci-only-app-password@db:5432/kubecompass?sslmode=disable' > "$KUBECOMPASS_DB_APP_URL_FILE"
printf '%s' ci-only-github-secret > "$KUBECOMPASS_GITHUB_CLIENT_SECRET_FILE"
db_uid=$(docker run --rm --entrypoint id postgres:17.6 -u postgres)
[[ "$db_uid" =~ ^[0-9]+$ ]]
as_root chown "$db_uid" "$KUBECOMPASS_DB_OWNER_PASSWORD_FILE" "$KUBECOMPASS_DB_APP_PASSWORD_FILE"
as_root chown 10001:10001 "$KUBECOMPASS_DB_OWNER_URL_FILE" "$KUBECOMPASS_DB_APP_URL_FILE" "$KUBECOMPASS_GITHUB_CLIENT_SECRET_FILE"

compose up -d --pull missing
for attempt in $(seq 1 30); do
  if compose cp proxy:/data/caddy/pki/authorities/local/root.crt "$tmp_dir/root.crt" 2>/dev/null; then break; fi
  sleep 1
done
test -s "$tmp_dir/root.crt"
base=https://localhost:18446
curl_opts=(--noproxy localhost --cacert "$tmp_dir/root.crt")
curl "${curl_opts[@]}" --retry 30 --retry-delay 1 --retry-all-errors --max-time 5 -fsS "$base/" -o /dev/null
curl "${curl_opts[@]}" -fsS "$base/api/auth/session" | grep -F '"authenticated":false'
test "$(curl "${curl_opts[@]}" -sS -o /dev/null -w '%{http_code}' "$base/api/v1/workspaces")" = 401
test "$(curl "${curl_opts[@]}" -sS -o /dev/null -w '%{http_code}' "$base/api/v1/summary")" = 404
test "$(curl "${curl_opts[@]}" -sS -o /dev/null -w '%{http_code}' -X POST -H 'Origin: https://other.example' "$base/api/auth/logout")" = 403
test "$(curl "${curl_opts[@]}" -sS -o /dev/null -w '%{http_code}' -X POST -H "Origin: $base" "$base/api/v1/workspaces/00000000-0000-0000-0000-000000000001/clusters/00000000-0000-0000-0000-000000000002/registration-token")" = 401
test "$(curl "${curl_opts[@]}" -sS -o /dev/null -D "$tmp_dir/login.headers" -w '%{http_code}' "$base/api/auth/github")" = 302
grep -i '^set-cookie: kubecompass_oauth_state=.*HttpOnly; Secure; SameSite=Lax' "$tmp_dir/login.headers" > /dev/null
for service in api db; do
  container=$(compose ps -q "$service")
  test "$(docker inspect --format '{{len .HostConfig.PortBindings}}' "$container")" = 0
done
db=$(compose ps -q db)
test "$(docker exec "$db" psql -U kubecompass_owner -d kubecompass -Atc "SELECT rolsuper OR rolcreatedb OR rolcreaterole OR rolbypassrls FROM pg_roles WHERE rolname='kubecompass_app'")" = f
test "$(docker exec "$db" psql -U kubecompass_owner -d kubecompass -Atc "SELECT has_schema_privilege('kubecompass_app','public','CREATE')")" = f
test "$(docker exec "$db" psql -U kubecompass_owner -d kubecompass -Atc "SELECT has_table_privilege('kubecompass_app','clusters','SELECT')")" = t
echo 'Candidate HTTPS, restricted DB role and access checks passed.'
