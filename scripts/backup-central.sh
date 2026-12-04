#!/usr/bin/env bash
# Run on the Docker host. The target must be the intended running PostgreSQL container.
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "Usage: $0 POSTGRES_CONTAINER BACKUP_DIRECTORY" >&2
  exit 2
fi
container=$1
backup_dir=$2
if [ ! -d "$backup_dir" ]; then
  echo "Backup directory must already exist." >&2
  exit 2
fi

umask 077
archive=$(mktemp "$backup_dir/kubecompass-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXXXX.dump.part")
trap 'rm -f -- "$archive"' EXIT
docker exec "$container" pg_dump -U kubecompass_owner -d kubecompass --format=custom --no-owner --no-privileges > "$archive"
# Read the archive inside the same image to verify its table of contents. A full
# restore to an isolated database is still required to validate recoverability.
docker exec -i "$container" pg_restore --list < "$archive" > /dev/null
final=${archive%.part}
mv -- "$archive" "$final"
trap - EXIT
printf 'Backup created: %s\n' "$final"
