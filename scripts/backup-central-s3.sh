#!/usr/bin/env bash
# Run manually on the DB host with AWS CLI v2 and an EC2 role scoped to the bucket.
set -euo pipefail
if [ "$#" -ne 3 ]; then
  echo "Usage: $0 POSTGRES_CONTAINER S3_BUCKET ENCRYPTED_SCRATCH_DIRECTORY" >&2
  exit 2
fi
container=$1
bucket=$2
scratch=$3
if [ ! -d "$scratch" ] || [ -z "$container" ] || [ -z "$bucket" ]; then
  echo 'A container, bucket and existing encrypted scratch directory are required.' >&2
  exit 2
fi
umask 077
archive=$(mktemp "$scratch/kubecompass-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXXXX.dump")
trap 'rm -f -- "$archive"' EXIT
docker exec "$container" pg_dump -U kubecompass_owner -d kubecompass --format=custom --no-owner --no-privileges > "$archive"
docker exec -i "$container" pg_restore --list < "$archive" > /dev/null
size=$(wc -c < "$archive" | tr -d '[:space:]')
if [ "$size" -eq 0 ] || [ "$size" -gt 5368709120 ]; then
  echo 'Backup is empty or exceeds the single-upload limit of 5 GiB.' >&2
  exit 1
fi
checksum=$(openssl dgst -sha256 -binary "$archive" | openssl base64 -A)
key="backups/$(basename "$archive")"
export AWS_PAGER=''
aws s3api put-object --bucket "$bucket" --key "$key" --body "$archive" \
  --server-side-encryption AES256 --checksum-algorithm SHA256 --checksum-sha256 "$checksum" \
  --if-none-match '*' --output json > /dev/null
read -r remote_size remote_checksum remote_encryption < <(aws s3api head-object --bucket "$bucket" --key "$key" \
  --checksum-mode ENABLED --query '[ContentLength,ChecksumSHA256,ServerSideEncryption]' --output text)
if [ "$remote_size" != "$size" ] || [ "$remote_checksum" != "$checksum" ] || [ "$remote_encryption" != AES256 ]; then
  echo 'Uploaded backup verification failed; retain the object for investigation.' >&2
  exit 1
fi
printf 'Encrypted S3 backup verified: s3://%s/%s\n' "$bucket" "$key"
