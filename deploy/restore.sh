#!/bin/bash
# Replaces the whole database with a backup file:
#
#   deploy/restore.sh <file.dump>
#
# Asks first, keeps what is there now in before-restore-<time>.dump, and
# leaves the API stopped; deploy.sh then brings it up (and migrates, when the
# backup is older than the code).
set -euo pipefail
file="$(cd "$(dirname "${1:?usage: deploy/restore.sh <file.dump>}")" && pwd)/$(basename "$1")"
cd "$(dirname "$0")"
. ./lib.sh
umask 077

compose up -d --wait --wait-timeout 120 db
if ! is_backup "$file"; then
  echo "$file is not a backup of this database." >&2
  exit 1
fi

echo "This replaces ALL data in the database with $file."
read -r -p "Type RESTORE to go on: " answer
if [ "$answer" != "RESTORE" ]; then
  echo "Nothing was changed."
  exit 1
fi

compose stop api
keep="before-restore-$(date -u +%Y%m%dT%H%M%SZ).dump"
compose exec -T db sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom' >"$keep"
echo "The data as it was: deploy/$keep (delete it when the restore is confirmed)."

# Into an empty database, all or nothing.
compose exec -T db sh -c '
  dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB" &&
  createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
compose exec -T db sh -c '
  pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --single-transaction --exit-on-error' <"$file"

last="$(awk '$3 == "ok" { last = $2 } END { print last }' deployed.log 2>/dev/null || true)"
echo "Restored. The API is stopped; start it with: deploy/deploy.sh ${last:-<full commit hash>}"
