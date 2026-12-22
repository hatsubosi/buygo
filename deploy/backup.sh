#!/bin/bash
# Dumps the database, compressed, to the private backup bucket. Run by cron
# once a day on the host (deploy/README.md). Once this run's dump is stored it
# deletes the dumps older than 14 days itself, and nothing else: a rule of the
# bucket would go on deleting after the backups stopped. A site that keeps its
# images itself has them copied there too, under images/.
#
# BUYGO_BACKUP_PING_URL, when set, is told how it went (backup_ping in lib.sh):
# a request to it once everything is stored, to it followed by /fail when the
# run fails. A ping that cannot be sent changes nothing about how this ends.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh
umask 077 # the dump holds everyone's address and phone number

file="$(mktemp "${TMPDIR:-/tmp}/buygo-backup.XXXXXX")"
finish() {
  local status=$?
  rm -f "$file"
  if [ "$status" != 0 ]; then
    log "backup FAILED" >&2
    backup_ping fail || true
  fi
}
trap finish EXIT

# After a restore or a picture clean-up that is running: up to an hour.
ops_lock 3600

backup_settings

# The whole dump first, then the upload: a dump that breaks off is never stored.
dump >"$file"
is_backup "$file"

# aws_s3 <arguments>: the aws-cli's s3 command against the backup bucket; reads
# standard input, so give it one it may have.
# -e NAME alone passes the value from here, so no key shows in the process list.
# R2 does not take the checksums newer CLIs add on their own.
aws_s3() {
  podman run --rm -i \
    -e BUCKET -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_DEFAULT_REGION -e AWS_ENDPOINT_URL \
    -e AWS_REQUEST_CHECKSUM_CALCULATION=when_required -e AWS_RESPONSE_CHECKSUM_VALIDATION=when_required \
    "$AWS_CLI_IMAGE" s3 "$@"
}

# prune_backups: deletes the dumps in the bucket that are older than 14 days.
# Only names of the form buygo-<time>.dump at the top of the bucket count (the
# listing asks for that prefix, expired_backups checks the whole name), so
# images/ and anything else stay. Fails when it could not list or delete one.
prune_backups() {
  local listing expired name failed=0
  listing="$(aws_s3 ls "s3://$BUCKET/buygo-" </dev/null)" || return 1
  expired="$(printf '%s\n' "$listing" | awk '{print $NF}' | expired_backups "$(date -u +%s)")" || return 1
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    if aws_s3 rm --only-show-errors "s3://$BUCKET/$name" </dev/null; then
      log "old backup removed: $name"
    else
      failed=1
    fi
  done <<<"$expired"
  return "$failed"
}

name="buygo-$(date -u +%Y%m%dT%H%M%SZ).dump"
aws_s3 cp --only-show-errors - "s3://$BUCKET/$name" <"$file"
log "backup ok: $name ($(wc -c <"$file" | tr -d ' ') bytes)"

# Only now, with this run's dump stored: a run that failed above deleted nothing.
# A failure here does not undo the backup, it is only reported.
if ! prune_backups; then
  log "clean-up of old backups FAILED (the new backup is stored)" >&2
fi

# After the dump, so every image it mentions is already there.
if own_storage; then
  copy_images here backup
  log "images backup ok"
fi

backup_ping ok || true
