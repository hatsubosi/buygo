#!/bin/bash
# Rehearses the README's 換主機或主機全毀時 on the running rehearsal:
#
#   deploy/rehearsal/up.sh cloudflare      # or direct
#   deploy/rehearsal/second-host.sh cloudflare
#
# It changes the database ("before"), takes a backup, copies that dump out of
# the stand-in bucket to this machine, changes the database again ("after"),
# destroys the host (down.sh: containers and volumes), builds a new one
# (up.sh: new random secrets, empty database) and restores the dump on it with
# the README's steps. It needs nothing from the old host but the dump. It ends
# with PASS or FAIL. About 13 minutes; the new host is left running, as after
# up.sh (clean up with down.sh --images).
#
# Not rehearsed, as the README says: real DNS and certificates, the Cloudflare
# dashboard (the dump comes out of the stand-in bucket with the old host's
# key), the password manager, replacing the GitHub secrets (README step 4),
# putting the old host's /opt/buygo/sites/*.caddy back (the new host has the
# other.caddy that up.sh makes), images kept on the host (restore-images.sh),
# deleting the accounts that were deleted after the backup, and cron firing
# (the crontab line is installed and read back, not waited for).
set -euo pipefail
MODE="${1:-}"
case "$MODE" in cloudflare | direct) ;; *)
  echo "usage: deploy/rehearsal/second-host.sh cloudflare|direct (the mode up.sh was run with)" >&2
  exit 2
  ;;
esac
cd "$(dirname "$0")/../.."
P=buygo-rehearsal
if [ "$(docker inspect -f '{{.State.Running}}' "$P-host" 2>/dev/null)" != true ]; then
  echo "No rehearsal host is running: deploy/rehearsal/up.sh $MODE first." >&2
  exit 2
fi
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-second-host.XXXXXX")"
trap 'rm -rf "$work"' EXIT
echo "The dump goes through $work (removed at the end)."

host() { docker exec -i "$P-host" "$@"; }
as_deploy() { host sudo -iu deploy "$@"; }
# sql: the SQL on standard input, run in the database (DB_USER and DB_NAME are
# the template's buygo).
sql() { as_deploy podman exec -i buygo-db psql -U buygo -d buygo -qAt; }
fails=0
check() { # <description> <expected> <actual>
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    fails=$((fails + 1))
    printf 'FAIL %s\n  expected: %s\n  actual:   %s\n' "$1" "$2" "$3"
  fi
}

echo "== The old host: a change before the backup, the backup, a change after it"
echo "CREATE TABLE rehearsal_marker (note text); INSERT INTO rehearsal_marker VALUES ('before');" | sql
# up.sh's rehearsal_picture table holds a picture's key, which prune-images.sh
# needs after the restore: it refuses a database that references none.
as_deploy bash -s <<'SCRIPT'
/opt/buygo/deploy/backup.sh >>/opt/buygo/deploy/backup.log 2>&1
SCRIPT
echo "INSERT INTO rehearsal_marker VALUES ('after');" | sql
check "the old host has both changes" "after before" "$(echo "SELECT note FROM rehearsal_marker ORDER BY 1" | sql | xargs)"

# The README gets the dump from the Cloudflare dashboard; here it comes out of
# the stand-in bucket with the old host's own key. Nothing else is taken.
key="$(host sed -n 's/^BUYGO_BACKUP_S3_ACCESS_KEY_ID=//p' /opt/buygo/deploy/.env)"
secret="$(host sed -n 's/^BUYGO_BACKUP_S3_SECRET_ACCESS_KEY=//p' /opt/buygo/deploy/.env)"
aws() {
  docker run --rm --network "$P" -v "$work:/out" \
    -e AWS_ACCESS_KEY_ID="$key" -e AWS_SECRET_ACCESS_KEY="$secret" -e AWS_DEFAULT_REGION=us-east-1 \
    -e AWS_ENDPOINT_URL=http://storage.internal:8333 \
    -e AWS_REQUEST_CHECKSUM_CALCULATION=when_required -e AWS_RESPONSE_CHECKSUM_VALIDATION=when_required \
    amazon/aws-cli:2.44.2 s3 "$@"
}
name="$(aws ls s3://backups/buygo- | awk '{ print $NF }' | sort | tail -n 1)"
echo "The newest backup in the bucket: $name"
aws cp --only-show-errors "s3://backups/$name" "/out/$name"
dump="$work/$name"
[ -s "$dump" ] || { echo "FAIL the dump did not come out of the bucket"; exit 1; }
unset key secret

echo "== The old host is destroyed (containers and volumes), a new one is built"
deploy/rehearsal/down.sh >/dev/null # without --images: up.sh below would build them again
check "no rehearsal container is left" 0 "$(docker ps -a --format '{{.Names}}' | grep -c "^$P" || true)"
deploy/rehearsal/up.sh "$MODE"

echo "== The new host: the README's steps, from the dump alone"
# Step 5 was up.sh's deployment (an empty database). Step 6: the dump to the host.
host tee /root/restore-me.dump <"$dump" >/dev/null
host install -m 600 -o deploy -g deploy /root/restore-me.dump /home/deploy/restore-me.dump
host rm /root/restore-me.dump
check "the new host has no marker yet" "" "$(echo "SELECT to_regclass('public.rehearsal_marker')" | sql)"
# A real new host has no backup.log of its own yet; up.sh made one.
as_deploy mv /opt/buygo/deploy/backup.log /opt/buygo/deploy/backup.log.rehearsal
# Step 7.
printf 'RESTORE\n' | as_deploy /opt/buygo/deploy/restore.sh /home/deploy/restore-me.dump | tee "$work/restore.out"
# Step 8: the version in the last line of the output.
hash="$(sed -n 's/^Restored\. .*deploy\.sh \([0-9a-f]\{40\}\)$/\1/p' "$work/restore.out")"
check "restore.sh names the version to deploy" 40 "${#hash}"
as_deploy /opt/buygo/deploy/deploy.sh "$hash" | tail -n 3
# The README's last step of a restore: until it, status.sh asks for it.
as_deploy /opt/buygo/deploy/prune-images.sh --apply
check "the hold records that run" applied "$(as_deploy cut -d ' ' -f 1 /opt/buygo/deploy/prune-hold)"
# Step 9: before the first backup status.sh has one thing to say.
status=0
report="$(as_deploy env BUYGO_STATUS_CONNECT_TO=127.0.0.1:8443 BUYGO_STATUS_MIN_CERT_DAYS=0 /opt/buygo/deploy/status.sh)" || status=$?
echo "$report" | grep -v '^OK'
check "status.sh before the first backup: exit status" 1 "$status"
check "status.sh before the first backup: only the backup" "ATTENTION  last backup: none in backup.log" "$(echo "$report" | grep '^ATTENTION  ')"
check "status.sh before the first backup: last line" "ATTENTION: 1 item(s)" "$(echo "$report" | tail -n 1)"
# The crontab line of launch-checklist.md section 9 (which `crontab -e` would
# add; here it comes in through standard input), and its confirmation:
# `crontab -l` has the line. The new host has no crontab before this.
check "the new host has no crontab yet" "no crontab for deploy" "$(as_deploy crontab -l 2>&1 || true)"
cronline='15 19 * * * /opt/buygo/deploy/backup.sh >> /opt/buygo/deploy/backup.log 2>&1'
printf '%s\n' "$cronline" | as_deploy crontab -
check "crontab -l shows the backup line" "$cronline" "$(as_deploy crontab -l)"
as_deploy bash -s <<'SCRIPT'
/opt/buygo/deploy/backup.sh >>/opt/buygo/deploy/backup.log 2>&1
SCRIPT
status=0
report="$(as_deploy env BUYGO_STATUS_CONNECT_TO=127.0.0.1:8443 BUYGO_STATUS_MIN_CERT_DAYS=0 /opt/buygo/deploy/status.sh)" || status=$?
echo "$report" | tail -n 4
check "status.sh after the first backup" "0 all ok" "$status $(echo "$report" | tail -n 1)"
# Step 11: both dumps. restore.sh keeps the empty database it replaced as
# before-restore-<time>.dump next to the scripts (restore.sh), so there are two.
check "the dump and restore.sh's before-restore dump are on the host" "2" "$(as_deploy bash -c 'ls /home/deploy/*.dump /opt/buygo/deploy/*.dump' | wc -l | tr -d ' ')"
as_deploy bash -c 'rm /home/deploy/restore-me.dump /opt/buygo/deploy/before-restore-*.dump'
check "no .dump is left on the host" "" "$(as_deploy bash -c 'ls /home/deploy/*.dump /opt/buygo/deploy/*.dump 2>/dev/null; true')"

echo "== What came back"
check "the 'before' change is there, the 'after' change is not" "before" "$(echo "SELECT note FROM rehearsal_marker ORDER BY 1" | sql)"
code="$(curl -sk -o /dev/null -w '%{http_code}' --max-time 20 --resolve buygo.localhost:443:127.0.0.1 https://buygo.localhost/api/health || true)"
check "the site answers from outside the host" 200 "$code"

if [ "$fails" = 0 ]; then
  echo "PASS: the dump alone restored the new host"
else
  echo "FAIL: $fails check(s) failed"
  exit 1
fi
