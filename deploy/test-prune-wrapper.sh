#!/bin/bash
# Tests when prune-images.sh lets `admin prune-images` delete pictures for good
# (lib.sh: prune_last_backup and the hold), how the script runs the command,
# the lock it shares with the other scripts, that restore.sh writes the hold,
# and that copy_images leaves trash/ out. Needs bash 3.2 or later, and python3
# where there is no flock; no host, no podman, no database, no bucket.
#
#   bash deploy/test-prune-wrapper.sh
#
# The seam is the PATH, as in test-backup-ping.sh: the scripts run unchanged
# from a copy of deploy/, with stand-ins for podman and systemctl first on PATH.
#
# Not covered: the command itself (api/) and a real host; the rehearsal runs
# prune-images.sh and restore.sh there (README.md, 在本機演練).
set -u
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-prune-test.XXXXXX")"
cleanup() {
  : >"$work/release"
  wait 2>/dev/null
  rm -rf "$work"
}
trap cleanup EXIT
# Nothing here reads the terminal: a stand-in that waits for it would hang.
exec </dev/null

fails=0
checks=0

# check <description> <expected> <actual>
check() {
  checks=$((checks + 1))
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    fails=$((fails + 1))
    printf 'FAIL %s\n  expected: %s\n  actual:   %s\n' "$1" "$2" "$3"
  fi
}
# yesno <command>...: yes when the command succeeds, no when not.
yesno() { if "$@"; then echo yes; else echo no; fi; }

mkdir -p "$work/deploy" "$work/bin"
cp "$here/lib.sh" "$here/prune-images.sh" "$here/restore.sh" "$here/restore-images.sh" "$here/backup.sh" "$work/deploy/"
D="$work/deploy"
SECRET=SENTINEL-9c1f
printf '%s\n' APP_ENV=production DB_PASSWORD=$SECRET BUYGO_S3_ENDPOINT=https://s3.example.invalid \
  BUYGO_S3_BUCKET=$SECRET-pics BUYGO_S3_ACCESS_KEY_ID=$SECRET BUYGO_S3_SECRET_ACCESS_KEY=$SECRET \
  BUYGO_BACKUP_S3_BUCKET=$SECRET-backups BUYGO_BACKUP_S3_ACCESS_KEY_ID=$SECRET \
  BUYGO_BACKUP_S3_SECRET_ACCESS_KEY=$SECRET >"$D/.env"

# Every call goes to $work/calls. `exec buygo-api admin prune-images` prints a
# report on standard error and ends with FAKE_STATUS; while $work/block exists
# it waits for $work/release. LEAVE leaves a process running behind it.
# `s3 ls` of the backup bucket lists the names in $work/bucket, and then fails
# while $work/lsfail exists, or kills the process in $work/kill.
cat >"$work/bin/podman" <<EOF
#!/bin/bash
echo "\$*" >>"$work/calls"
case "\$*" in
  "exec buygo-api admin prune-images"*)
    if [ -e "$work/block" ]; then
      : >"$work/started"
      for _ in \$(seq 1 300); do [ -e "$work/release" ] && break; sleep 0.1; done
    fi
    if [ -n "\${LEAVE:-}" ]; then sleep 5 >/dev/null 2>&1 & fi
    printf 'prune-images\n  "$SECRET"\nthe last line of the report\n\n' >&2
    exit "\${FAKE_STATUS:-0}"
    ;;
  *pg_restore*--list*) cat >/dev/null; echo "1; 1259 16385 TABLE DATA public users postgres" ;;
  *pg_restore*) cat >/dev/null; exit "\${FAKE_RESTORE:-0}" ;;
  *psql*) cat >"$work/psql"; echo "psql after restore" >>"$work/calls" ;;
  *dropdb*) echo "hold at dropdb: \$(cat "$work/deploy/prune-hold" 2>/dev/null || echo none)" >>"$work/calls" ;;
  *pg_dump*) echo PGDMP ;;
  *" s3 ls "*)
    if [ -e "$work/kill" ]; then kill -9 "\$(cat "$work/kill")"; exit 1; fi
    sed 's/^/2020-01-01 00:00:00        12 /' "$work/bucket" 2>/dev/null
    [ ! -e "$work/lsfail" ] || exit 1
    ;;
  run*) cat >/dev/null 2>&1 ;;
esac
exit 0
EOF
printf '#!/bin/bash\nexit 0\n' >"$work/bin/systemctl"
chmod +x "$work/bin/podman" "$work/bin/systemctl"
# macOS has no flock: a stand-in that takes the same lock on the descriptor.
if ! command -v flock >/dev/null; then
  cat >"$work/bin/flock" <<'EOF'
#!/usr/bin/env python3
import fcntl, sys, time
wait = 0 if sys.argv[1] == "-n" else float(sys.argv[2])
end = time.time() + wait
while True:
    try:
        fcntl.flock(int(sys.argv[-1]), fcntl.LOCK_EX | fcntl.LOCK_NB)
        break
    except OSError:
        if time.time() >= end:
            sys.exit(1)
        time.sleep(0.1)
EOF
  chmod +x "$work/bin/flock"
fi
PATH="$work/bin:$PATH"

# prune [arguments]: runs the script; prints its exit status, leaves its output
# in $work/out and the calls of podman in $work/calls.
prune() {
  : >"$work/calls"
  bash "$D/prune-images.sh" "$@" >"$work/out" 2>&1
  echo $?
}
# command_run: what was asked of the API container.
command_run() { sed -n 's/^exec buygo-api admin //p' "$work/calls"; }
# fresh [backup.log lines]...: no prune.log, no hold, this backup.log.
fresh() {
  rm -rf "$D/prune.log" "$D/prune-hold" "$D/backup.log" "$work/bucket" "$work/lsfail" "$work/kill"
  [ $# = 0 ] || printf '%s\n' "$@" >"$D/backup.log"
  in_bucket_of_log
}
# in_bucket_of_log: the bucket holds the dump of the log's last "backup ok".
in_bucket_of_log() { awk '$3 == "ok:" { n = $4 } END { if (n != "") print n }' "$D/backup.log" 2>/dev/null >"$work/bucket" || true; }
bare_ok() { echo "2020-01-01T00:00:00Z backup ok: buygo-$1.dump (1 bytes)"; }
ok_line() {
  bare_ok "$1"
  echo '2020-01-01T00:00:01Z clean-up of old backups ok'
}
CLEANUP='2020-01-01T00:00:01Z clean-up of old backups FAILED (the new backup is stored)'
hold() { if [ -e "$D/prune-hold" ]; then cat "$D/prune-hold"; else echo none; fi; }

# apply_with <description> <what follows --apply>: the arguments the command gets.
apply_with() {
  check "$1: exit 0" 0 "$(prune --apply)"
  check "$1" "prune-images --apply$2" "$(command_run)"
}
withheld() { # <description> <reason>
  apply_with "$1" ""
  check "$1: says why" yes "$(yesno grep -qF "Nothing will be deleted from trash/ this time: $2" "$work/out")"
}

fresh
withheld "no backup.log" "there is no backup.log to read."
fresh ""
withheld "empty backup.log" "backup.log has no successful backup."
fresh "2020-01-01T00:00:00Z backup FAILED" "2020-01-02T00:00:00Z backup FAILED" "2020-01-02T00:00:00Z images backup ok"
withheld "only failed backups" "backup.log has no successful backup."
fresh "$(ok_line 20200102T030405Z)"
apply_with "a successful backup" " --last-backup 2020-01-02T03:04:05Z"
fresh "$(ok_line 20200102T030405Z)" "$CLEANUP"
withheld "a FAILED line beside an ok line" "the clean-up of old backups FAILED after the last backup"
fresh "$(ok_line 20200101T000000Z)" "$(bare_ok 20200102T030405Z)"
withheld "nothing said about the clean-up after the last backup" "backup.log does not say that old backups were cleaned up"
fresh "$(ok_line 20200101T000000Z)" "$(bare_ok 20200102T030405Z)" "$CLEANUP"
withheld "failed clean-up after the last backup" "the clean-up of old backups FAILED after the last backup, buygo-20200102T030405Z.dump."
fresh "$(ok_line 20200101T000000Z)" "$CLEANUP" "$(ok_line 20200102T030405Z)"
apply_with "a failed clean-up, then a clean backup" " --last-backup 2020-01-02T03:04:05Z"
fresh "$(ok_line 20200101T000000Z)" "$(ok_line 20200230T000000Z)"
withheld "a name that is no time, after a good one" "the last backup's name holds no time: buygo-20200230T000000Z.dump."
fresh "$(ok_line 20200101T000000Z)" "2020-01-02T00:00:00Z backup ok: something-else (1 bytes)" "2020-01-02T00:00:01Z clean-up of old backups ok"
withheld "another name" "the last backup's name holds no time: something-else."
fresh "$(ok_line 29990101T000000Z)"
withheld "a backup in the future" "the last backup is dated in the future: buygo-29990101T000000Z.dump."

# The decision itself, at fixed times.
decide() { # <now>: status and output of prune_last_backup
  (
    cd "$D" && . ./lib.sh
    out="$(prune_last_backup backup.log prune-hold "$1")"
    echo "$? $out"
  )
}
now=1797621300 # 2026-12-18T19:15:00Z
status_of() { decide "$1" | cut -d ' ' -f 1; }
fresh "$(ok_line 20261218T191500Z)"
check "a backup made this second" "0 2026-12-18T19:15:00Z" "$(decide $now)"
check "backups kept 60 days: withheld" 1 "$(cd "$D" && . ./lib.sh && BACKUP_KEEP_DAYS=60 && prune_last_backup backup.log prune-hold $now >/dev/null; echo $?)"
check "a backup a second ahead: withheld" 1 "$(status_of $((now - 1)))"
# Logs that must never count as cleaned up.
fresh "$(bare_ok 20261218T191500Z)" "2026-12-18T19:15:01Z clean-up of old backups FAIL"
check "a FAILED line cut short: withheld" 1 "$(status_of $now)"
fresh "$(bare_ok 20261218T191500Z)" "2026-12-18T19:15:01Z backup FAILED"
check "the clean-up interrupted (backup FAILED): withheld" 1 "$(status_of $now)"
# Windows line ends: backup.sh writes none, so the log was edited or copied.
fresh "$(bare_ok 20261218T191500Z)"$'\r' $'2026-12-18T19:15:01Z clean-up of old backups ok\r'
check "CRLF line ends: withheld" 1 "$(status_of $now)"
fresh "$(ok_line 20261218T191500Z)"
printf 'applied 2026-12-01T00:00:00Z\n\n\n' >"$D/prune-hold"
check "blank lines after the hold's line count for nothing" "0 2026-12-18T19:15:00Z" "$(decide $now)"
rm -f "$D/prune-hold"

# at <name time>: backup.log with one successful backup of then.
at() { ok_line "$1" >"$D/backup.log"; }
echo "applied 2026-12-01T00:00:00Z" >"$D/prune-hold"
at 20261216T000000Z
check "exactly 15 days after the hold's time: withheld" 1 "$(status_of $now)"
at 20261216T000100Z
check "15 days and a minute after it" "0 2026-12-16T00:01:00Z" "$(decide $now)"
at 20261202T000000Z
check "a day after it: withheld" 1 "$(status_of $now)"
at 20261101T000000Z
check "a backup from before it: withheld" 1 "$(status_of $now)"
at 20261217T000000Z
for content in "pending 2020-01-01T00:00:00Z" "" "garbage" "applied" "applied yesterday" \
  "applied 2020-01-01T00:00:00Z extra" "applied 2999-01-01T00:00:00Z"; do
  echo "$content" >"$D/prune-hold"
  check "hold '$content': withheld" 1 "$(status_of $now)"
done
printf 'applied 2020-01-01T00:00:00Z\ngarbage\n' >"$D/prune-hold"
check "a second line in the hold: withheld" 1 "$(status_of $now)"
rm -f "$D/prune-hold"
mkdir "$D/prune-hold"
check "a hold that is a folder: withheld" 1 "$(status_of $now)"
rmdir "$D/prune-hold"
ln -s /nonexistent/x "$D/prune-hold"
check "a hold that points nowhere: withheld" 1 "$(status_of $now)"
rm -f "$D/prune-hold"
if [ "$(id -u)" != 0 ]; then
  echo "applied 2020-01-01T00:00:00Z" >"$D/prune-hold"
  chmod 000 "$D/prune-hold"
  check "a hold that cannot be read: withheld" 1 "$(status_of $now)"
  rm -f "$D/prune-hold"
fi

# The hold through the script. A pending hold never stops a run.
B="$(ok_line 20200102T030405Z)"
fresh "$B"
echo "pending 2020-01-01T00:00:00Z" >"$D/prune-hold"
check "pending: a report runs" 0 "$(prune)"
check "pending: a report-only run leaves it" "pending 2020-01-01T00:00:00Z" "$(hold)"
check "pending: a failing --apply keeps its status" 3 "$(FAKE_STATUS=3 prune --apply)"
check "pending: a failing --apply leaves it" "pending 2020-01-01T00:00:00Z" "$(hold)"
before="$(date -u +%s)"
withheld "pending: --apply" "the database was restored and no prune-images.sh --apply has succeeded since."
after="$(date -u +%s)"
recorded="$(cd "$D" && . ./lib.sh && hold_state prune-hold)"
check "pending: an --apply that succeeds records it" applied "${recorded% *}"
when="${recorded#applied }"
check "pending: with the time of that run" yes "$(yesno test "${when:-0}" -ge "$before" -a "${when:-0}" -le "$after")"
logged="$(tail -n 1 "$D/prune.log")"
check "pending: prune.log calls that run the first since the restore" yes "$(yesno grep -q 'nothing deleted: this is the first --apply since the database was restored' <<<"$logged")"
check "pending: prune.log no longer says none has succeeded" no "$(yesno grep -q 'no prune-images.sh --apply has succeeded' <<<"$logged")"
kept="$(hold)"
sleep 1
check "applied: the next --apply" 0 "$(prune --apply)"
check "applied: the time stays the first one" "$kept" "$(hold)"
fresh "$B"
echo garbage >"$D/prune-hold"
prune >/dev/null
check "garbage: a report-only run leaves it" garbage "$(hold)"
FAKE_STATUS=1 prune --apply >/dev/null
check "garbage: a failing --apply leaves it" garbage "$(hold)"
check "garbage: an --apply that succeeds, exit 0" 0 "$(prune --apply)"
check "garbage: an --apply that succeeds leaves it too" garbage "$(hold)"
check "garbage: says so" yes "$(yesno grep -q 'cannot be read: this run is not recorded' "$work/out")"
check "garbage: prune.log says so" yes "$(yesno grep -q 'hold still pending: prune-hold cannot be read' "$D/prune.log")"
# A time written by hand in another shape, with the clock behind the restore:
# recording "now" would start the 15 days before the restore happened.
echo "pending 2999-01-01 00:00:00" >"$D/prune-hold"
prune --apply >/dev/null
check "a pending hold with an unreadable time is not recorded" "pending 2999-01-01 00:00:00" "$(hold)"
fresh "$B"
prune --apply >/dev/null
check "no hold: --apply writes none" none "$(hold)"
echo "pending 2999-01-01T00:00:00Z" >"$D/prune-hold"
check "clock behind the restore: exit 0" 0 "$(prune --apply)"
check "clock behind the restore: stays pending" "pending 2999-01-01T00:00:00Z" "$(hold)"
check "clock behind the restore: says so" yes "$(yesno grep -q 'this run is not recorded' "$work/out")"
check "clock behind the restore: prune.log says so" yes "$(yesno grep -q 'the clock is behind the restore' "$D/prune.log")"

# What the bucket holds, at fixed times. T is 2026-12-18T19:15:00Z, now.
bucket() { # <name>...: status of judge_bucket_backups
  (cd "$D" && . ./lib.sh && printf '%s\n' "$@" | judge_bucket_backups 2026-12-18T19:15:00Z $now >/dev/null; echo $?)
}
Tn=buygo-20261218T191500Z.dump
check "bucket: T's dump alone" 0 "$(bucket $Tn)"
check "bucket: empty" 1 "$(bucket)"
check "bucket: T's dump absent" 1 "$(bucket buygo-20261217T191500Z.dump)"
check "bucket: a dump exactly 14 days older" 0 "$(bucket buygo-20261204T191500Z.dump $Tn)"
check "bucket: a dump more than 14 days older" 1 "$(bucket buygo-20261204T191459Z.dump $Tn)"
check "bucket: a dump dated in the future" 1 "$(bucket $Tn buygo-20261218T191501Z.dump)"
check "bucket: other names are ignored" 0 "$(bucket images/ before-restore-20200101T000000Z.dump buygo-20200101T000000Z.dump.bak notes $Tn)"

# The same through the script.
B="$(ok_line 20200120T000000Z)"
# refused_by_bucket <description> <reason>: the other steps still run.
refused_by_bucket() {
  withheld "$1" "$2"
  check "$1: prune.log says why" yes "$(yesno grep -qF "[nothing deleted: $2" "$D/prune.log")"
}
fresh "$B"
apply_with "the bucket agrees" " --last-backup 2020-01-20T00:00:00Z"
check "the bucket was asked for its dumps" 1 "$(grep -c ' s3 ls s3://.*/buygo-$' "$work/calls")"
fresh "$B"
: >"$work/lsfail"
refused_by_bucket "the listing fails" "the backup bucket could not be listed"
check "the listing fails: no setting value in prune.log" no "$(yesno grep -q "$SECRET" "$D/prune.log")"
fresh "$B"
echo buygo-20200119T000000Z.dump >"$work/bucket"
refused_by_bucket "T's dump is not in the bucket" "the backup bucket does not hold buygo-20200120T000000Z.dump"
fresh "$B"
echo buygo-20200101T000000Z.dump >>"$work/bucket"
refused_by_bucket "an old dump is still there" "the backup bucket still holds buygo-20200101T000000Z.dump"
fresh "$B"
echo buygo-29990101T000000Z.dump >>"$work/bucket"
refused_by_bucket "a dump from the future is there" "the backup bucket holds a dump dated in the future"
fresh "$B"
printf '%s\n' images/ before-restore-20190101T000000Z.dump >>"$work/bucket"
apply_with "names that are no dumps" " --last-backup 2020-01-20T00:00:00Z"
fresh "$B"
grep -v '^BUYGO_BACKUP_S3_BUCKET=' "$D/.env" >"$work/env.cut"
cp "$D/.env" "$work/env.whole"
cp "$work/env.cut" "$D/.env"
refused_by_bucket "the bucket's settings are missing" "the backup bucket could not be listed"
cp "$work/env.whole" "$D/.env"
B="$(ok_line 20200102T030405Z)"

# The arguments.
fresh "$B"
check "report only: exit 0" 0 "$(prune)"
check "report only: no --apply, no --last-backup" "prune-images" "$(command_run)"
check "report only: the report is shown" yes "$(yesno grep -qx 'the last line of the report' "$work/out")"
for bad in "--last-backup 2020-01-01T00:00:00Z" "--apply --last-backup 2020-01-01T00:00:00Z" \
  "--last-backup=2020-01-01T00:00:00Z" "--force" "apply" "--apply --apply" "--max-move" "--max-move 0" \
  "--max-move abc" "--max-move -1" "--max-move 1 --max-move 2"; do
  # shellcheck disable=SC2086 # the words are separate arguments
  check "refused: $bad" 2 "$(prune $bad)"
  check "refused: $bad: nothing run" "" "$(cat "$work/calls")"
done
check "--max-move 5: exit 0" 0 "$(prune --max-move 5)"
check "--max-move 5 is passed on" "prune-images --max-move 5" "$(command_run)"
check "--apply --max-move 5: exit 0" 0 "$(prune --apply --max-move 5)"
check "--apply --max-move 5 is passed on" "prune-images --apply --last-backup 2020-01-02T03:04:05Z --max-move 5" "$(command_run)"

# prune.log.
fresh "$B"
check "the command's status is the script's" 7 "$(FAKE_STATUS=7 prune)"
check "one line" 1 "$(wc -l <"$D/prune.log" | tr -d ' ')"
check "the line" "report exit 7: the last line of the report" "$(cut -d ' ' -f 2- "$D/prune.log")"
check "it starts with the time" yes "$(yesno grep -qE '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z ' "$D/prune.log")"
prune --apply >/dev/null
check "one more line for the next run" 2 "$(wc -l <"$D/prune.log" | tr -d ' ')"
check "the second line" "apply exit 0: the last line of the report" "$(tail -n 1 "$D/prune.log" | cut -d ' ' -f 2-)"
check "no setting value in prune.log" no "$(yesno grep -q "$SECRET" "$D/prune.log")"

# The lock.
fresh "$B"
rm -f "$work/started" "$work/release"
: >"$work/block"
: >"$work/calls"
bash "$D/prune-images.sh" --apply >"$work/first" 2>&1 &
first=$!
for _ in $(seq 1 100); do
  [ -e "$work/started" ] && break
  sleep 0.1
done
check "the first run is inside the command" yes "$(yesno test -e "$work/started")"
rm "$work/block" # a second command would not wait, and would show in the calls
bash "$D/prune-images.sh" --apply >"$work/second" 2>&1
check "a second run is refused" 1 "$?"
check "a second run says why" yes "$(yesno grep -q 'is running' "$work/second")"
check "the command ran once" 1 "$(grep -c 'admin prune-images' "$work/calls")"
bash "$D/backup.sh" >"$work/backup" 2>&1 &
backup=$!
printf 'RESTORE\n' | bash "$D/restore.sh" "$D/.env" >"$work/restore" 2>&1 &
restore=$!
# Both say they wait once they reach the lock; a fixed pause was too short on a busy machine.
for _ in $(seq 1 300); do
  grep -q 'Waiting, up to' "$work/restore" 2>/dev/null && grep -q 'Waiting, up to' "$work/backup" 2>/dev/null && break
  sleep 0.1
done
# (restore.sh reads the file it was given before it takes the lock.)
check "a backup waits for it: no dump yet" 0 "$(grep -c pg_dump "$work/calls")"
check "a restore waits for it: no hold yet" none "$(hold)"
check "a waiting restore says so" yes "$(yesno grep -q 'Waiting, up to 3600 s, for the backup, restore or picture clean-up' "$work/restore")"
: >"$work/release"
wait "$first"
check "the first run ends well" 0 "$?"
wait "$backup"
check "the backup runs after it" 0 "$?"
wait "$restore"
check "the restore runs after it" 0 "$?"
check "the refused run wrote no line" 1 "$(wc -l <"$D/prune.log" | tr -d ' ')"
rm -f "$D"/before-restore-*.dump
fresh "$B"
LEAVE=yes prune >/dev/null
check "a process podman leaves behind does not keep the lock" 0 "$(prune)"

# restore.sh writes the hold.
restore() {
  printf '%s\n' "$1" | bash "$D/restore.sh" "$D/.env" >"$work/restore" 2>&1
  echo $?
}
fresh "$B"
check "a restore that was not confirmed: exit 1" 1 "$(restore no)"
check "a restore that was not confirmed: no hold" none "$(hold)"
: >"$work/calls"
echo "applied 2020-01-01T00:00:00Z" >"$D/prune-hold"
check "a restore: exit 0" 0 "$(restore RESTORE)"
check "a restore: the hold is pending again" pending "$(hold | cut -d ' ' -f 1)"
check "a restore: unsent notifications are marked skipped" yes \
  "$(yesno grep -q "UPDATE notifications SET done_at = now(), outcome = 'skipped' WHERE done_at IS NULL" "$work/psql")"
for mark in deadline_reminded_for deadline_closed_posted_for; do
  for table in group_buys events; do
    check "a restore: $table: $mark is set" yes "$(yesno grep -q "UPDATE $table SET $mark = " "$work/psql")"
  done
done
check "a restore: that happens after the import" yes \
  "$(yesno test "$(grep -n 'psql after restore' "$work/calls" | tail -n 1 | cut -d : -f 1)" -gt "$(grep -n 'pg_restore -U' "$work/calls" | tail -n 1 | cut -d : -f 1)")"
check "a restore: the hold is private" 1 "$(find "$D/prune-hold" -perm 600 | wc -l | tr -d ' ')"
check "a restore: the hold was there before the database was dropped" "hold at dropdb: pending" \
  "$(grep '^hold at dropdb' "$work/calls" | cut -d ' ' -f 1-4)"
withheld "after a restore: --apply" "the database was restored"
rm -f "$D/prune-hold"
check "a restore that breaks off fails" 1 "$(FAKE_RESTORE=1 restore RESTORE)"
check "a restore that breaks off leaves a pending hold" pending "$(hold | cut -d ' ' -f 1)"

# restore-images.sh takes the lock too.
cp "$D/.env" "$work/env.whole"
printf '%s\n' BUYGO_S3_ENDPOINT=http://storage:8333 BUYGO_BACKUP_S3_ENDPOINT=https://backup.example.invalid >>"$D/.env"
exec 8>>"$D/.ops.lock"
check "the test takes the lock" 0 "$(flock -n 8; echo $?)"
: >"$work/calls"
bash "$D/restore-images.sh" >"$work/images" 2>&1 8>&- &
images=$!
sleep 1.5
check "restore-images waits for the lock: nothing copied yet" 0 "$(grep -c rclone "$work/calls")"
exec 8>&-
wait "$images"
check "restore-images runs after it" 0 "$?"
check "restore-images then copies" 1 "$(grep -c rclone "$work/calls")"
cp "$work/env.whole" "$D/.env"

# The lines backup.sh itself writes, read by prune_last_backup.
real_backup() { # <file for standard error, or empty for the log>
  : >"$work/calls"
  if [ -n "$1" ]; then
    bash "$D/backup.sh" >>"$D/backup.log" 2>"$1"
  else
    bash "$D/backup.sh" >>"$D/backup.log" 2>&1
  fi
}
decide_now() { decide "$(date -u +%s)"; }
fresh
real_backup ""
check "real backup, clean-up done: exit 0" 0 "$?"
check "real backup, clean-up done: a time" 0 "$(decide_now | cut -d ' ' -f 1)"
fresh
: >"$work/lsfail"
real_backup ""
check "real backup, clean-up failed: a backup is stored" 1 "$(grep -c ' backup ok: ' "$D/backup.log")"
check "real backup, clean-up failed: withheld, and why" "1 the clean-up of old backups FAILED" "$(decide_now | cut -d ' ' -f 1-7)"
fresh
: >"$work/lsfail"
real_backup "$work/stderr"
check "real backup, FAILED only on standard error: not in the log" 0 "$(grep -c FAILED "$D/backup.log")"
check "real backup, FAILED only on standard error: withheld" 1 "$(decide_now | cut -d ' ' -f 1)"
fresh
: >"$work/calls"
(
  bash -c 'echo $$ >"$1"; exec bash "$2" >>"$3" 2>&1' _ "$work/kill" "$D/backup.sh" "$D/backup.log"
  true
) 2>/dev/null
rm -f "$work/kill"
check "real backup killed before the clean-up: the backup is in the log" 1 "$(grep -c ' backup ok: ' "$D/backup.log")"
check "real backup killed before the clean-up: nothing about the clean-up" 0 "$(grep -c 'clean-up' "$D/backup.log")"
check "real backup killed before the clean-up: withheld" 1 "$(decide_now | cut -d ' ' -f 1)"

# copy_images leaves trash/ out, both ways.
for way in "here backup" "backup here"; do
  : >"$work/calls"
  # shellcheck disable=SC2086
  (cd "$D" && . ./lib.sh && copy_images $way) >/dev/null 2>&1
  check "copy_images $way: trash/ is left out" yes "$(yesno grep -qF -- "--exclude trash/**" "$work/calls")"
done

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
