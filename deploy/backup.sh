#!/bin/bash
# Dumps the database, compressed, to the private backup bucket. Run by cron
# once a day on the host (deploy/README.md); the bucket's own rule deletes
# what is older than 14 days.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh
umask 077 # the dump holds everyone's address and phone number

file="$(mktemp "${TMPDIR:-/tmp}/buygo-backup.XXXXXX")"
finish() {
  local status=$?
  rm -f "$file"
  [ "$status" = 0 ] || log "backup FAILED" >&2
}
trap finish EXIT

need BUYGO_S3_ENDPOINT BUYGO_BACKUP_S3_BUCKET BUYGO_BACKUP_S3_ACCESS_KEY_ID BUYGO_BACKUP_S3_SECRET_ACCESS_KEY
BUCKET="$(setting BUYGO_BACKUP_S3_BUCKET)"
AWS_ACCESS_KEY_ID="$(setting BUYGO_BACKUP_S3_ACCESS_KEY_ID)"
AWS_SECRET_ACCESS_KEY="$(setting BUYGO_BACKUP_S3_SECRET_ACCESS_KEY)"
AWS_DEFAULT_REGION="$(setting BUYGO_S3_REGION)"
AWS_DEFAULT_REGION="${AWS_DEFAULT_REGION:-auto}"
AWS_ENDPOINT_URL="$(setting BUYGO_S3_ENDPOINT)"
export BUCKET AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_DEFAULT_REGION AWS_ENDPOINT_URL

# The whole dump first, then the upload: a dump that breaks off is never stored.
dump >"$file"
is_backup "$file"

name="buygo-$(date -u +%Y%m%dT%H%M%SZ).dump"
# -e NAME alone passes the value from here, so no key shows in the process list.
# R2 does not take the checksums newer CLIs add on their own.
podman run --rm -i \
  -e BUCKET -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_DEFAULT_REGION -e AWS_ENDPOINT_URL \
  -e AWS_REQUEST_CHECKSUM_CALCULATION=when_required -e AWS_RESPONSE_CHECKSUM_VALIDATION=when_required \
  docker.io/amazon/aws-cli:2.43.4 s3 cp --only-show-errors - "s3://$BUCKET/$name" <"$file"
log "backup ok: $name ($(wc -c <"$file" | tr -d ' ') bytes)"
