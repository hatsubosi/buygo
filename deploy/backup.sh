#!/bin/bash
# Dumps the database, compressed, to the private backup bucket. Run by cron
# once a day on the host (deploy/README.md); the bucket's own rule deletes
# what is older than 14 days. A site that keeps its images itself has them
# copied there too, under images/, which that rule must leave alone.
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

backup_settings

# The whole dump first, then the upload: a dump that breaks off is never stored.
dump >"$file"
is_backup "$file"

name="buygo-$(date -u +%Y%m%dT%H%M%SZ).dump"
# -e NAME alone passes the value from here, so no key shows in the process list.
# R2 does not take the checksums newer CLIs add on their own.
podman run --rm -i \
  -e BUCKET -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_DEFAULT_REGION -e AWS_ENDPOINT_URL \
  -e AWS_REQUEST_CHECKSUM_CALCULATION=when_required -e AWS_RESPONSE_CHECKSUM_VALIDATION=when_required \
  docker.io/amazon/aws-cli:2.44.2 s3 cp --only-show-errors - "s3://$BUCKET/$name" <"$file"
log "backup ok: $name ($(wc -c <"$file" | tr -d ' ') bytes)"

# After the dump, so every image it mentions is already there.
if own_storage; then
  copy_images here backup
  log "images backup ok"
fi
