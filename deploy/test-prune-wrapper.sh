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
cp "$here/lib.sh" "$here/prune-images.sh" "$here/restore.sh" "$here/backup.sh" "$work/deploy/"
D="$work/deploy"
SECRET=SENTINEL-9c1f
printf '%s\n' APP_ENV=production DB_PASSWORD=$SECRET BUYGO_S3_ENDPOINT=https://s3.example.invalid \
  BUYGO_S3_BUCKET=$SECRET-pics BUYGO_S3_ACCESS_KEY_ID=$SECRET BUYGO_S3_SECRET_ACCESS_KEY=$SECRET \
  BUYGO_BACKUP_S3_BUCKET=$SECRET-backups BUYGO_BACKUP_S3_ACCESS_KEY_ID=$SECRET \
  BUYGO_BACKUP_S3_SECRET_ACCESS_KEY=$SECRET >"$D/.env"

# Every call goes to $work/calls. `exec buygo-api admin prune-images` prints a
# report on standard error and ends with FAKE_STATUS; while $work/block exists
# it waits for $work/release. LEAVE leaves a process running behind it.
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
  *pg_dump*) echo PGDMP ;;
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
  rm -rf "$D/prune.log" "$D/prune-hold" "$D/backup.log"
  [ $# = 0 ] || printf '%s\n' "$@" >"$D/backup.log"
}
ok_line() { echo "2020-01-01T00:00:00Z backup ok: buygo-$1.dump (1 bytes)"; }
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
fresh "$(ok_line 20200101T000000Z)" "$(ok_line 20200102T030405Z)" "$CLEANUP"
withheld "failed clean-up after the last backup" "the clean-up of old backups FAILED after the last backup, buygo-20200102T030405Z.dump."
fresh "$(ok_line 20200101T000000Z)" "$CLEANUP" "$(ok_line 20200102T030405Z)"
apply_with "a failed clean-up, then a clean backup" " --last-backup 2020-01-02T03:04:05Z"
fresh "$(ok_line 20200101T000000Z)" "$(ok_line 20200230T000000Z)"
withheld "a name that is no time, after a good one" "the last backup's name holds no time: buygo-20200230T000000Z.dump."
fresh "$(ok_line 20200101T000000Z)" "2020-01-02T00:00:00Z backup ok: something-else (1 bytes)"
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
check "a backup a second ahead: withheld" 1 "$(status_of $((now - 1)))"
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
prune --apply >/dev/null
check "garbage: an --apply that succeeds records" applied "$(hold | cut -d ' ' -f 1)"
fresh "$B"
prune --apply >/dev/null
check "no hold: --apply writes none" none "$(hold)"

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
sleep 1.5
# (restore.sh reads the file it was given before it takes the lock.)
check "a backup waits for it: no dump yet" 0 "$(grep -c pg_dump "$work/calls")"
check "a restore waits for it: no hold yet" none "$(hold)"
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
echo "applied 2020-01-01T00:00:00Z" >"$D/prune-hold"
check "a restore: exit 0" 0 "$(restore RESTORE)"
check "a restore: the hold is pending again" pending "$(hold | cut -d ' ' -f 1)"
check "a restore: the hold is private" "-rw-------" "$(ls -l "$D/prune-hold" | cut -c1-10)"
withheld "after a restore: --apply" "the database was restored"
rm -f "$D/prune-hold"
check "a restore that breaks off fails" 1 "$(FAKE_RESTORE=1 restore RESTORE)"
check "a restore that breaks off leaves a pending hold" pending "$(hold | cut -d ' ' -f 1)"

# copy_images leaves trash/ out, both ways.
for way in "here backup" "backup here"; do
  : >"$work/calls"
  # shellcheck disable=SC2086
  (cd "$D" && . ./lib.sh && copy_images $way) >/dev/null 2>&1
  check "copy_images $way: trash/ is left out" yes "$(yesno grep -qF -- "--exclude trash/**" "$work/calls")"
done

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
