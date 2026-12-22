#!/bin/bash
# Clears pictures nothing refers to any more (`admin prune-images`, in the API
# container), by hand:
#
#   deploy/prune-images.sh                  report only: nothing is changed
#   deploy/prune-images.sh --apply          moves to trash/, brings back, deletes
#   deploy/prune-images.sh --apply --max-move N     after the 20% stop
#
# Deleting from trash/ cannot be undone, and the command deletes only when it
# is told when the last backup was made. This script alone decides that
# (prune_last_backup in lib.sh), which is why --last-backup is not taken here.
# README.md, 清掉沒人用的圖片.
set -euo pipefail

usage() {
  echo "usage: deploy/prune-images.sh [--apply] [--max-move N]" >&2
  exit 2
}
apply="" max=""
while (($#)); do
  case "$1" in
    --apply)
      [ -z "$apply" ] || usage
      apply=yes
      ;;
    --max-move)
      { [ -z "$max" ] && (($# > 1)) && [[ "$2" =~ ^[1-9][0-9]*$ ]]; } || usage
      max="$2"
      shift
      ;;
    *) usage ;;
  esac
  shift
done

cd "$(dirname "$0")"
. ./lib.sh
umask 077
# Not while a backup or a restore runs, nor a second one of these.
ops_lock 0

args=(prune-images)
mode=report
# What prune.log says besides the report's last line.
note=""
if [ -n "$apply" ]; then
  mode=apply
  args+=(--apply)
  now="$(date -u +%s)"
  why=""
  # What backup.log says, and then what the backup bucket holds.
  if last="$(prune_last_backup backup.log prune-hold "$now")"; then
    why="$(bucket_backups "$last" "$now")" || why="${why:-the backup bucket could not be checked}"
  else
    why="$last"
  fi
  if [ -z "$why" ]; then
    args+=(--last-backup "$last")
  else
    echo "Nothing will be deleted from trash/ this time: $why."
    note=" [nothing deleted: $why]"
  fi
fi
[ -z "$max" ] || args+=(--max-move "$max")

report="$(mktemp "${TMPDIR:-/tmp}/buygo-prune.XXXXXX")"
trap 'rm -f "$report"' EXIT
# The command reports on standard error.
set +e
podman exec buygo-api admin "${args[@]}" </dev/null 2>&1 | tee "$report"
status="${PIPESTATUS[0]}"
set -e

line="$(grep -v '^[[:space:]]*$' "$report" | tail -n 1 | tr -d '\000-\037' | cut -c 1-300 || true)"

# The first --apply that succeeds after a restore has brought back what the
# restored database uses; the 15 days count from now.
if [ "$mode" = apply ] && [ "$status" = 0 ] && [ "$(hold_state prune-hold)" = pending ]; then
  since="$(hold_since prune-hold)"
  if [ -z "$since" ]; then
    # Without the restore's time there is nothing to hold this clock against.
    echo "$PWD/prune-hold cannot be read: this run is not recorded. Write it again as the README says (restoring the database), then run --apply again."
    note="$note [hold still pending: prune-hold cannot be read]"
  elif (($(date -u +%s) < since)); then
    echo "The clock is behind the time of the restore in $PWD/prune-hold: this run is not recorded. Set the clock right and run --apply again."
    note="$note [hold still pending: the clock is behind the restore]"
  elif write_hold prune-hold applied; then
    echo "First successful --apply since the restore: trash/ is emptied again with backups made more than 15 days from now."
    # The reason above was true when this run started; it no longer is.
    note=" [nothing deleted: this is the first --apply since the database was restored]"
  else
    echo "Could not write $PWD/prune-hold; nothing is deleted from trash/ until a later --apply records it." >&2
    note="$note [hold still pending: it could not be written]"
  fi
fi
log "$mode exit $status: $line$note" >>prune.log
exit "$status"
