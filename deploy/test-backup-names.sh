#!/bin/bash
# Tests which backup names backup.sh deletes (lib.sh: backup_epoch and
# expired_backups). Needs only bash 3.2 or later, no bucket, no podman, and
# works with GNU and BSD date alike because it never calls date.
#
#   bash deploy/test-backup-names.sh
#
# Not covered: the listing and deleting in backup.sh's prune_backups, which
# talk to a real bucket.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-backup-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT
# lib.sh wants a production .env in the current folder; nothing in it is used.
echo "APP_ENV=production" >"$work/.env"
cd "$work" || exit 1
# shellcheck source=lib.sh
. "$here/lib.sh"

# 2026-12-18T19:15:00Z. Exactly 14 days earlier is 2026-12-04T19:15:00Z.
NOW=1797621300
fails=0
checks=0

# check <description> <expected output> <actual output>
check() {
  checks=$((checks + 1))
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    fails=$((fails + 1))
    printf 'FAIL %s\n  expected: %s\n  actual:   %s\n' "$1" "$2" "$3"
  fi
}

# expired <name>...: what expired_backups prints for these names, on one line.
expired() {
  printf '%s\n' "$@" | expired_backups "$NOW" | tr '\n' ' '
}

# The clock reading of the names, against values worked out independently.
check "epoch of 1970-01-01" "0" "$(backup_epoch buygo-19700101T000000Z.dump)"
check "epoch of a leap day" "951782400" "$(backup_epoch buygo-20000229T000000Z.dump)"
check "epoch of the reference time" "$NOW" "$(backup_epoch buygo-20261218T191500Z.dump)"
check "epoch of 14 days earlier" "1796411700" "$(backup_epoch buygo-20261204T191500Z.dump)"

check "nothing old" "" "$(expired buygo-20261218T191500Z.dump buygo-20261217T191500Z.dump buygo-20261205T000000Z.dump)"
check "no names at all" "" "$(expired)"
check "some old" "buygo-20261101T191500Z.dump buygo-20261203T191500Z.dump " \
  "$(expired buygo-20261101T191500Z.dump buygo-20261217T191500Z.dump buygo-20261203T191500Z.dump buygo-20261218T191500Z.dump)"
check "all old" "buygo-20200101T000000Z.dump buygo-20250630T120000Z.dump " \
  "$(expired buygo-20200101T000000Z.dump buygo-20250630T120000Z.dump)"

# The boundary: older than 14 days goes, 14 days exactly stays.
check "exactly 14 days stays" "" "$(expired buygo-20261204T191500Z.dump)"
check "one second over 14 days goes" "buygo-20261204T191459Z.dump " "$(expired buygo-20261204T191459Z.dump)"
check "one second under 14 days stays" "" "$(expired buygo-20261204T191501Z.dump)"

# Not dumps: never deleted, however old they look.
check "images are never deleted" "" \
  "$(expired images/ images/buygo-20200101T000000Z.dump images/abc.webp 'PRE images/')"
check "other objects are never deleted" "" \
  "$(expired notes.txt buygo-20200101T000000Z.dump.bak old-buygo-20200101T000000Z.dump buygo-20200101T000000Z.dump/ BUYGO-20200101T000000Z.dump)"
check "an empty line is skipped" "" "$(expired '')"

# Malformed: not deleted either.
check "month 13" "" "$(expired buygo-20201301T000000Z.dump)"
check "day 0" "" "$(expired buygo-20200100T000000Z.dump)"
check "30 February" "" "$(expired buygo-20200230T000000Z.dump)"
check "29 February, not a leap year" "" "$(expired buygo-20190229T000000Z.dump)"
check "29 February, a leap year, is a date" "buygo-20200229T000000Z.dump " "$(expired buygo-20200229T000000Z.dump)"
check "hour 24" "" "$(expired buygo-20200101T240000Z.dump)"
check "letters in the time" "" "$(expired buygo-2020010AT000000Z.dump)"
check "too short" "" "$(expired buygo-20200101T0000Z.dump)"
check "no Z" "" "$(expired buygo-20200101T000000.dump)"
check "before 1970" "" "$(expired buygo-19690101T000000Z.dump)"
check "dated after now" "" "$(expired buygo-20270101T000000Z.dump)"
check "malformed and old in one list" "buygo-20200101T000000Z.dump " \
  "$(expired buygo-20201301T000000Z.dump buygo-20200101T000000Z.dump images/ junk)"

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
