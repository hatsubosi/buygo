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

systemctl --user start buygo-db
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

# Not while a backup or a picture clean-up runs.
ops_lock 3600

systemctl --user stop buygo-api
keep="before-restore-$(date -u +%Y%m%dT%H%M%SZ).dump"
dump >"$keep"
echo "The data as it was: $PWD/$keep (delete it when the restore is confirmed)."

# From here on the database may use pictures that prune-images moved to trash/:
# nothing is deleted from there until prune-images.sh --apply has succeeded and
# 15 days of backups have followed (lib.sh, prune_last_backup). Written before
# the old database is dropped, so that a restore that breaks off leaves it too.
write_hold prune-hold pending

# Into an empty database, all or nothing.
# shellcheck disable=SC2016 # for the shell in the container
in_db 'dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" "$POSTGRES_DB"' </dev/null
# shellcheck disable=SC2016
in_db 'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --single-transaction --exit-on-error' <"$file"

# What the backup held as unsent may have been sent since, or be long out of
# date: no letter of it goes out. A deadline within a day, or passed within
# the last one, may have been told since too: it is marked as acted on, so
# that nobody is told a second time. Before the API is started; an older
# backup has no such table or no such columns.
# shellcheck disable=SC2016
in_db 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -q -v ON_ERROR_STOP=1' <<'SQL'
DO $$ BEGIN
  IF to_regclass('public.notifications') IS NOT NULL THEN
    UPDATE notifications SET done_at = now(), outcome = 'skipped' WHERE done_at IS NULL;
  END IF;
  IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public'
      AND table_name = 'group_buys' AND column_name = 'deadline_reminded_for') THEN
    UPDATE group_buys SET deadline_reminded_for = deadline
      WHERE status = 'open' AND deadline BETWEEN now() AND now() + interval '24 hours';
    UPDATE group_buys SET deadline_closed_posted_for = deadline
      WHERE status = 'open' AND deadline BETWEEN now() - interval '24 hours' AND now();
    UPDATE events SET deadline_reminded_for = registration_deadline
      WHERE status = 'open' AND registration_deadline BETWEEN now() AND now() + interval '24 hours';
    UPDATE events SET deadline_closed_posted_for = registration_deadline
      WHERE status = 'open' AND registration_deadline BETWEEN now() - interval '24 hours' AND now();
  END IF;
END $$;
SQL

last="$(awk '$3 == "ok" { last = $2 } END { print last }' deployed.log 2>/dev/null || true)"
echo "Restored. The API is stopped; start it with: $PWD/deploy.sh ${last:-<full commit hash>}"
echo "Everything since the backup is undone. Accounts deleted since then are back, logins and"
echo "addresses included: list them from $PWD/$keep (deploy/README.md in the repository, 備份與還原, step 2a)"
echo "and, once the API is up, delete them again with 'admin delete-user' (step 3a). Personal"
echo "data cleared 90 days after archiving is cleared again when the API starts."
echo "With the API up (and, when the images are kept here, after restore-images.sh), run"
echo "$PWD/prune-images.sh --apply and read \"restored:\" in its report."
