#!/bin/bash
# Dumps the database, compressed, to the private backup bucket. Run by cron
# once a day on the host (deploy/README.md); the bucket's own rule deletes
# what is older than 14 days.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh
umask 077 # the dump holds everyone's address and phone number

dump="$(mktemp "${TMPDIR:-/tmp}/buygo-backup.XXXXXX")"
finish() {
  local status=$?
  rm -f "$dump"
  [ "$status" = 0 ] || log "backup FAILED" >&2
}
trap finish EXIT

# The whole dump first, then the upload: a dump that breaks off is never stored.
compose exec -T db sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom' >"$dump"
is_backup "$dump"

name="buygo-$(date -u +%Y%m%dT%H%M%SZ).dump"
# shellcheck disable=SC2016 # $BUCKET and $1 are for the shell in the container
compose run --rm -T backup 'test -n "$BUCKET" && aws s3 cp --only-show-errors - "s3://$BUCKET/$1"' upload "$name" <"$dump"
log "backup ok: $name ($(wc -c <"$dump" | tr -d ' ') bytes)"
