#!/bin/bash
# Tests what status.sh judges from the log files (lib.sh: judge_deployed,
# judge_backup, judge_prune, judge_cloudflare) and from the numbers it reads from the host
# (judge_container, judge_unit, judge_disk, judge_site, judge_preview,
# judge_certificate).
# Needs only bash 3.2 or later and awk; no host, no podman, no network, and it
# never calls date.
#
#   bash deploy/test-status.sh
#
# Not covered: the commands that read the host (podman, systemctl, df, curl,
# openssl). The rehearsal covers those (README.md, 在本機演練).
set -u
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-status-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT
# lib.sh wants a production .env in the current folder; nothing in it is used.
echo "APP_ENV=production" >"$work/.env"
cd "$work" || exit 1
# shellcheck source=lib.sh
. "$here/lib.sh"

# 2026-12-18T19:15:00Z.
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

# verdicts <output>: the first word of each line, on one line ("OK ATTENTION").
verdicts() { printf '%s\n' "$1" | awk '{ printf "%s%s", sep, $1; sep = " " }'; }

# backup <log text>: judge_backup's output for a backup.log with this text.
backup() {
  printf '%s' "$1" >backup.log
  judge_backup backup.log "$NOW"
}

OK_LINE='2026-12-18T14:15:00Z backup ok: buygo-20261218T141500Z.dump (1234 bytes)'

out="$(backup "$OK_LINE
")"
check "fresh backup: both items ok" "OK OK" "$(verdicts "$out")"
check "fresh backup: its name and age" "OK         last backup: buygo-20261218T141500Z.dump, 5 h ago" "$(printf '%s\n' "$out" | sed -n 1p)"

check "35 hours old is ok" "OK OK" "$(verdicts "$(backup '2026-12-17T08:15:00Z backup ok: buygo-20261217T081500Z.dump (1 bytes)
')")"
out="$(backup '2026-12-17T06:15:00Z backup ok: buygo-20261217T061500Z.dump (1 bytes)
')"
check "37 hours old needs attention" "ATTENTION OK" "$(verdicts "$out")"
check "37 hours old: the line says why" "ATTENTION  last backup: buygo-20261217T061500Z.dump, 37 h ago (more than 36 h)" "$(printf '%s\n' "$out" | sed -n 1p)"
check "exactly 36 hours old is ok" "OK OK" "$(verdicts "$(backup '2026-12-17T07:15:00Z backup ok: buygo-20261217T071500Z.dump (1 bytes)
')")"
out="$(backup '2026-12-10T19:15:00Z backup ok: buygo-20261210T191500Z.dump (1 bytes)
')"
check "8 days old is read in days" "ATTENTION  last backup: buygo-20261210T191500Z.dump, 8 d ago (more than 36 h)" "$(printf '%s\n' "$out" | sed -n 1p)"

out="$(backup "")"
check "an empty log: no backup" "ATTENTION OK" "$(verdicts "$out")"
rm -f backup.log
check "no log file: no backup" "ATTENTION OK" "$(verdicts "$(judge_backup backup.log "$NOW")")"
check "only images lines is no backup" "ATTENTION OK" \
  "$(verdicts "$(backup '2026-12-18T14:15:00Z images backup ok
')")"

check "a healthy log that ends with the pictures' copy" "OK         last backup: buygo-20261218T141500Z.dump, 5 h ago
OK         backup failures in the last 14 days: 0" "$(backup "$OK_LINE
2026-12-18T14:15:09Z clean-up of old backups ok
2026-12-18T14:15:20Z images backup ok
")"

check "the clean-up's ok line is neither a backup nor a failure" "OK         last backup: buygo-20261218T141500Z.dump, 5 h ago
OK         backup failures in the last 14 days: 0" "$(backup "$OK_LINE
2026-12-18T14:15:09Z clean-up of old backups ok
")"

# The newest ok line counts, not the first.
out="$(backup '2026-12-01T19:15:00Z backup ok: buygo-20261201T191500Z.dump (1 bytes)
'"$OK_LINE
")"
check "the last ok line counts" "OK OK" "$(verdicts "$out")"

out="$(backup "2026-12-15T19:15:00Z backup FAILED
$OK_LINE
")"
check "FAILED 3 days ago" "OK ATTENTION" "$(verdicts "$out")"
check "FAILED 3 days ago: counted, with its time" "ATTENTION  backup failures in the last 14 days: 1 (latest 2026-12-15T19:15:00Z)" "$(printf '%s\n' "$out" | sed -n 2p)"
check "FAILED 20 days ago" "OK OK" "$(verdicts "$(backup "2026-11-28T19:15:00Z backup FAILED
$OK_LINE
")")"
check "FAILED exactly 14 days ago counts" "OK ATTENTION" "$(verdicts "$(backup "2026-12-04T19:15:00Z backup FAILED
$OK_LINE
")")"
check "FAILED 14 days and a second ago is over" "OK OK" "$(verdicts "$(backup "2026-12-04T19:14:59Z backup FAILED
$OK_LINE
")")"
out="$(backup "2026-12-16T19:15:00Z clean-up of old backups FAILED (the new backup is stored)
$OK_LINE
")"
check "a failed clean-up counts" "OK ATTENTION" "$(verdicts "$out")"
out="$(backup "2026-12-14T19:15:00Z backup FAILED
2026-12-16T19:15:00Z clean-up of old backups FAILED (the new backup is stored)
2026-11-01T19:15:00Z backup FAILED
$OK_LINE
")"
check "two recent and one old: two" "ATTENTION  backup failures in the last 14 days: 2 (latest 2026-12-16T19:15:00Z)" "$(printf '%s\n' "$out" | sed -n 2p)"
check "FAILED in a name is not a failure" "OK OK" "$(verdicts "$(backup "2026-12-15T19:15:00Z old backup removed: FAILED-buygo-1.dump
$OK_LINE
")")"
check "a line without a time is skipped" "OK OK" "$(verdicts "$(backup "backup FAILED
$OK_LINE
")")"
check "no trailing newline" "OK ATTENTION" "$(verdicts "$(backup "$OK_LINE
2026-12-15T19:15:00Z backup FAILED")")"

# prune <prune.log text> [hold text]: judge_prune's output.
prune() {
  rm -f prune-hold
  printf '%s' "$1" >prune.log
  [ $# = 1 ] || echo "$2" >prune-hold
  judge_prune prune.log prune-hold "$NOW"
}
RUN='2026-12-18T14:15:00Z apply exit 0: expire ran
'
rm -f prune.log prune-hold
check "clean-up never run" "INFO       pictures clean-up: never run" "$(judge_prune prune.log prune-hold "$NOW")"
check "clean-up: last run fine" "OK         pictures clean-up: apply run 5 h ago, exit 0" "$(prune "$RUN")"
check "clean-up: a report run" "OK         pictures clean-up: report run 5 h ago, exit 0" "$(prune '2026-12-18T14:15:00Z report exit 0: expire would run
')"
check "clean-up: the last run failed" "ATTENTION  pictures clean-up: apply run 5 h ago failed (exit 1): admin failed" "$(prune "$RUN"'2026-12-18T14:15:00Z apply exit 1: admin failed
')"
check "clean-up: a failure that a later run fixed" "OK" "$(prune '2026-12-17T14:15:00Z apply exit 1: admin failed
'"$RUN" | awk '{ print $1 }')"
check "clean-up: a restore waits" "ATTENTION  pictures clean-up: apply run 5 h ago, exit 0; the database was restored: run prune-images.sh --apply" "$(prune "$RUN" 'pending 2026-12-18T15:00:00Z')"
check "clean-up: a restore waits, never run" "ATTENTION  pictures clean-up: never run; the database was restored: run prune-images.sh --apply" "$(prune '' 'pending 2026-12-18T15:00:00Z')"
check "clean-up: a restore waits and the run failed" "ATTENTION  pictures clean-up: apply run 5 h ago failed (exit 1): x; the database was restored: run prune-images.sh --apply" "$(prune '2026-12-18T14:15:00Z apply exit 1: x
' 'pending 2026-12-18T15:00:00Z')"
check "clean-up: a garbage hold counts as waiting" "ATTENTION" "$(prune "$RUN" 'what' | awk '{ print $1 }')"
check "clean-up: a hold that cannot be read says what to do" "ATTENTION  pictures clean-up: apply run 5 h ago, exit 0; prune-hold cannot be read: write it again as the README says, then run prune-images.sh --apply" "$(prune "$RUN" 'pending 2026-12-18 15:00:00')"
check "clean-up: nothing was deleted, and why" "OK         pictures clean-up: apply run 5 h ago, exit 0 (nothing deleted: the backup bucket could not be listed)" "$(prune '2026-12-18T14:15:00Z apply exit 0: expire did not run: no --last-backup [nothing deleted: the backup bucket could not be listed]
')"
check "clean-up: an applied hold is fine" "OK" "$(prune "$RUN" 'applied 2026-12-18T14:15:00Z' | awk '{ print $1 }')"
check "clean-up: an unreadable line" "ATTENTION  pictures clean-up: last line of prune.log unreadable" "$(prune 'garbage
')"
rm -f prune.log prune-hold

# cloudflare <log text>: judge_cloudflare's output.
cloudflare() {
  printf '%s' "$1" >cloudflare-ips.log
  judge_cloudflare cloudflare-ips.log "$NOW"
}

check "unchanged 2 days ago" "OK         Cloudflare addresses: 2 d ago: unchanged (22 ranges)" "$(cloudflare '2026-12-16T04:10:00Z unchanged (22 ranges)
')"
check "unchanged 10 days ago" "ATTENTION" "$(cloudflare '2026-12-08T04:10:00Z unchanged (22 ranges)
' | awk '{ print $1 }')"
out="$(cloudflare '2026-12-08T04:10:00Z unchanged (22 ranges)
')"
check "unchanged 10 days ago: the line says why" "ATTENTION  Cloudflare addresses: last run 10 d ago (more than 9 d): unchanged (22 ranges)" "$out"
check "unchanged 8 days ago is ok" "OK" "$(cloudflare '2026-12-10T04:10:00Z unchanged (22 ranges)
' | awk '{ print $1 }')"
check "changed 1 day ago" "OK" "$(cloudflare '2026-12-17T19:15:00Z changed: added 1.2.3.0/24; removed none
' | awk '{ print $1 }')"
out="$(cloudflare '2026-12-16T04:10:00Z unchanged (22 ranges)
2026-12-18T04:10:00Z failed: fetching https://www.cloudflare.com/ips-v4: HTTP 503
')"
check "failed this morning" "ATTENTION  Cloudflare addresses: 15 h ago: failed: fetching https://www.cloudflare.com/ips-v4: HTTP 503" "$out"
check "refused" "ATTENTION" "$(cloudflare '2026-12-18T04:10:00Z refused: 6 ranges would be added (at most 5)
' | awk '{ print $1 }')"
check "an old failure that a later run fixed" "OK" "$(cloudflare '2026-12-11T04:10:00Z failed: fetching x: HTTP 503
2026-12-18T04:10:00Z unchanged (22 ranges)
' | awk '{ print $1 }')"
check "skipped is ok, however old (direct mode)" "OK" "$(cloudflare '2026-10-01T04:10:00Z skipped: the firewall is not in cloudflare mode (firewall.sh direct, or not run); nothing done
' | awk '{ print $1 }')"
check "an empty log" "ATTENTION  Cloudflare addresses: no run in cloudflare-ips.log" "$(cloudflare '')"
rm -f cloudflare-ips.log
check "no log file" "ATTENTION  Cloudflare addresses: no run in cloudflare-ips.log" "$(judge_cloudflare cloudflare-ips.log "$NOW")"
check "a last line without a time" "ATTENTION  Cloudflare addresses: last line unreadable: failed: x" "$(cloudflare 'failed: x
')"

# deployed <log text>: judge_deployed's output.
deployed() {
  printf '%s' "$1" >deployed.log
  judge_deployed deployed.log
}
H1=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
H2=fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210
check "deployed ok" "OK         deployed version: $H2 (deployed 2026-12-17T10:00:00Z)" "$(deployed "2026-12-16T10:00:00Z $H1 ok
2026-12-17T10:00:00Z $H2 ok
")"
check "the last attempt failed" "ATTENTION  deployed version: $H1, but the last attempt failed: 2026-12-17T10:00:00Z $H2 failed: checking https://x" \
  "$(deployed "2026-12-16T10:00:00Z $H1 ok
2026-12-17T10:00:00Z $H2 failed: checking https://x
")"
check "pulled lines between are skipped" "OK         deployed version: $H2 (deployed 2026-12-17T10:00:00Z)" "$(deployed "2026-12-16T09:59:00Z $H1 pulled ghcr.io/x/buygo-api:$H1@sha256:aa ghcr.io/x/buygo-web:$H1@sha256:bb
2026-12-16T10:00:00Z $H1 ok
2026-12-17T09:59:00Z $H2 pulled ghcr.io/x/buygo-api:$H2@sha256:cc ghcr.io/x/buygo-web:$H2@sha256:dd
2026-12-17T10:00:00Z $H2 ok
")"
check "a pull and then nothing (killed)" "OK         deployed version: $H1 (deployed 2026-12-16T10:00:00Z)" "$(deployed "2026-12-16T10:00:00Z $H1 ok
2026-12-17T09:59:00Z $H2 pulled ghcr.io/x/buygo-api:$H2@sha256:cc
")"
check "an old failure, then ok" "OK" "$(deployed "2026-12-15T10:00:00Z $H2 failed: pulling x (nothing was changed)
2026-12-16T10:00:00Z $H1 ok
" | awk '{ print $1 }')"
check "only failures" "ATTENTION  deployed version: no successful deployment in deployed.log" "$(deployed "2026-12-15T10:00:00Z $H2 failed: pulling x (nothing was changed)
")"
check "an empty log" "ATTENTION  deployed version: no successful deployment in deployed.log" "$(deployed "")"
rm -f deployed.log
check "no log" "ATTENTION  deployed version: no successful deployment in deployed.log" "$(judge_deployed deployed.log)"

# What the host's commands report.
check "container up and healthy" "OK         container buygo-api: Up 3 hours (healthy)" "$(judge_container buygo-api 'Up 3 hours (healthy)')"
check "container up, no health check" "OK" "$(judge_container buygo-web 'Up 3 hours' | awk '{ print $1 }')"
check "container unhealthy" "ATTENTION" "$(judge_container buygo-api 'Up 3 hours (unhealthy)' | awk '{ print $1 }')"
check "container starting" "ATTENTION" "$(judge_container buygo-api 'Up 2 seconds (starting)' | awk '{ print $1 }')"
check "container exited" "ATTENTION" "$(judge_container buygo-api 'Exited (137) 2 minutes ago' | awk '{ print $1 }')"
check "container missing" "ATTENTION  container buygo-api: not found" "$(judge_container buygo-api '')"
check "unit active, no restarts" "OK         unit buygo-api: active, 0 restarts" "$(judge_unit buygo-api active 0)"
check "unit active, one restart" "ATTENTION  unit buygo-api: active, 1 restart(s) since it was started" "$(judge_unit buygo-api active 1)"
check "unit failed" "ATTENTION  unit buygo-api: failed" "$(judge_unit buygo-api failed 0)"
check "unit unknown" "ATTENTION  unit buygo-api: unknown" "$(judge_unit buygo-api '' '')"
check "unit active, restarts unreadable" "ATTENTION  unit buygo-api: active, unknown restart(s) since it was started" "$(judge_unit buygo-api active '')"
check "disk 79%" "OK         disk /opt/buygo: 79% used" "$(judge_disk /opt/buygo 79)"
check "disk 80%" "ATTENTION  disk /opt/buygo: 80% used (80 or more, or unreadable)" "$(judge_disk /opt/buygo 80)"
check "disk unreadable" "ATTENTION" "$(judge_disk /opt/buygo '' | awk '{ print $1 }')"
check "site 200" "OK         site: https://example.org/api/health answers 200" "$(judge_site https://example.org 200)"
check "site 502" "ATTENTION  site: https://example.org/api/health answers 502 (expected 200)" "$(judge_site https://example.org 502)"
check "site no answer" "ATTENTION  site: https://example.org/api/health answers 000 (expected 200)" "$(judge_site https://example.org 000)"
TAG='<meta property="og:image" content="https://example.org/social-card.png" />'
check "preview tags: the site's image" "OK         preview tags: https://example.org/ has its og:image" "$(judge_preview https://example.org 200 "<head>$TAG</head>")"
NO_TAG="ATTENTION  preview tags: https://example.org/ has no og:image under this address (the page's template is not applied)"
# The page as it is on disk: the tag is inside a template action.
# shellcheck disable=SC2016 # must arrive unexpanded
check "preview tags: the template not applied" "$NO_TAG" "$(judge_preview https://example.org 200 '<!--% printf `<meta property="og:image" content="%s/social-card.png" />` (env "BUYGO_SITE_ORIGIN") %-->')"
check "preview tags: another address" "$NO_TAG" "$(judge_preview https://example.org 200 '<meta property="og:image" content="https://example.org.invalid/social-card.png" />')"
check "preview tags: no page" "$NO_TAG" "$(judge_preview https://example.org 200 '')"
check "preview tags: no answer" "ATTENTION  preview tags: https://example.org/ could not be fetched" "$(judge_preview https://example.org 000 '')"
check "preview tags: another status" "ATTENTION  preview tags: https://example.org/ answered 502 (expected 200)" "$(judge_preview https://example.org 502 '')"
check "preview tags: another status with the tag in its page" "ATTENTION  preview tags: https://example.org/ answered 502 (expected 200)" "$(judge_preview https://example.org 502 "<head>$TAG</head>")"
check "certificate 60 days" "OK         certificate: 60 days left" "$(judge_certificate 60)"
check "certificate 14 days" "OK" "$(judge_certificate 14 | awk '{ print $1 }')"
check "certificate 13 days" "ATTENTION" "$(judge_certificate 13 | awk '{ print $1 }')"
check "certificate expired" "ATTENTION" "$(judge_certificate -2 | awk '{ print $1 }')"
check "certificate 0 days, 0 allowed" "OK" "$(judge_certificate 0 0 | awk '{ print $1 }')"
check "certificate 3 days, 5 wanted" "ATTENTION  certificate: 3 days left (under 5, or unreadable)" "$(judge_certificate 3 5)"
check "certificate unreadable" "ATTENTION" "$(judge_certificate '' | awk '{ print $1 }')"

# The pictures stored: what the listing says (list_images' last two lines).
GB5=5000000000
listing() { printf '2026-12-18 10:00:00 123 a.webp\nTotal Objects: %s\n   Total Size: %s\n' "$1" "$2" | tail -n 2; }
check "pictures: a small bucket" "OK         pictures stored: 1234 objects, 280.3 MB (ATTENTION from 5.0 GB or 20000 objects)" "$(judge_images 0 "$(listing 1234 280300000)" $GB5 20000 60)"
check "pictures: empty bucket" "OK         pictures stored: 0 objects, 0 B (ATTENTION from 5.0 GB or 20000 objects)" "$(judge_images 0 "$(listing 0 0)" $GB5 20000 60)"
check "pictures: just under both limits" "OK" "$(judge_images 0 "$(listing 19999 4999999999)" $GB5 20000 60 | awk '{ print $1 }')"
check "pictures: 6 GB" "ATTENTION  pictures stored: 3000 objects, 6.0 GB (ATTENTION from 5.0 GB or 20000 objects)" "$(judge_images 0 "$(listing 3000 6000000000)" $GB5 20000 60)"
check "pictures: exactly 5 GB" "ATTENTION" "$(judge_images 0 "$(listing 10 5000000000)" $GB5 20000 60 | awk '{ print $1 }')"
check "pictures: 25000 objects" "ATTENTION  pictures stored: 25000 objects, 1.2 GB (ATTENTION from 5.0 GB or 20000 objects)" "$(judge_images 0 "$(listing 25000 1234567890)" $GB5 20000 60)"
check "pictures: exactly 20000 objects" "ATTENTION" "$(judge_images 0 "$(listing 20000 1)" $GB5 20000 60 | awk '{ print $1 }')"
check "pictures: leading zeros are not octal" "OK         pictures stored: 8 objects, 9 B (ATTENTION from 5.0 GB or 20000 objects)" "$(judge_images 0 "$(listing 008 009)" $GB5 20000 60)"
check "pictures: a lowered limit" "ATTENTION  pictures stored: 3 objects, 1.5 KB (ATTENTION from 1 B or 5 objects)" "$(judge_images 0 "$(listing 3 1500)" 1 5 60)"
check "pictures: garbage" "ATTENTION  pictures stored: not counted (the answer could not be read)" "$(judge_images 0 'something else' $GB5 20000 60)"
check "pictures: empty output" "ATTENTION  pictures stored: not counted (the answer could not be read)" "$(judge_images 0 '' $GB5 20000 60)"
check "pictures: only one of the two numbers" "ATTENTION  pictures stored: not counted (the answer could not be read)" "$(judge_images 0 'Total Objects: 5' $GB5 20000 60)"
check "pictures: a number that is not a number" "ATTENTION  pictures stored: not counted (the answer could not be read)" "$(judge_images 0 "$(listing 5x 10)" $GB5 20000 60)"
check "pictures: the command failed" "ATTENTION  pictures stored: not counted (the listing failed, exit 255: key, bucket or network)" "$(judge_images 255 "$(listing 1 1)" $GB5 20000 60)"
check "pictures: out of time" "ATTENTION  pictures stored: not counted (no answer within 60 s)" "$(judge_images 124 '' $GB5 20000 60)"
# Other statuses a stopped or broken run can give are the general reason, not "no answer".
check "pictures: killed (137)" "ATTENTION  pictures stored: not counted (the listing failed, exit 137: key, bucket or network)" "$(judge_images 137 '' $GB5 20000 60)"
check "pictures: podman could not run the image" "ATTENTION  pictures stored: not counted (podman could not run the aws-cli image; the first backup pulls it)" "$(judge_images 125 '' $GB5 20000 60)"
check "pictures: settings missing" "ATTENTION  pictures stored: not counted (the image bucket's settings are not all in .env)" "$(judge_images 64 '' $GB5 20000 60)"
check "size_text 999 B" "999 B" "$(size_text 999)"
check "size_text 1000 B" "1.0 KB" "$(size_text 1000)"
check "size_text 999999999" "999.9 MB" "$(size_text 999999999)"
# What list_images asks podman for, with a stand-in podman that records its
# arguments: --init (without it the aws-cli, as process 1, ignores the SIGTERM
# that timeout sends, and the listing outlives its time: 181 s for 60 s,
# 2026-12-18), the keys by name only, the image never pulled.
stub="$work/stub"
mkdir -p "$stub/bin"
printf '#!/bin/bash\nprintf "%%s\\n" "$@" >"%s/args"\nprintf "Total Objects: 2\\n   Total Size: 30\\n"\n' "$stub" >"$stub/bin/podman"
chmod +x "$stub/bin/podman"
printf 'BUYGO_S3_BUCKET=pics\nBUYGO_S3_ACCESS_KEY_ID=KEYID-SENTINEL\nBUYGO_S3_SECRET_ACCESS_KEY=SECRET-SENTINEL\nBUYGO_S3_ENDPOINT=http://s3.invalid\n' >"$stub/.env"
# (a stand-in timeout too: macOS has none)
got="$(cd "$stub" && PATH="$stub/bin:$PATH" && timeout() { shift; "$@"; } && list_images 5)"
check "list_images: the stand-in's answer comes through" "Total Objects: 2
   Total Size: 30" "$got"
check "list_images: podman gets --init" "1" "$(grep -cx -e '--init' "$stub/args")"
check "list_images: the image is never pulled" "1" "$(grep -cx -e '--pull=never' "$stub/args")"
check "list_images: no key in the arguments" "0" "$(grep -c 'SENTINEL' "$stub/args")"
check "list_images: the keys go in by name" "1" "$(grep -cx 'AWS_SECRET_ACCESS_KEY' "$stub/args")"
check "list_images without settings" "64" "$(list_images 1 >/dev/null 2>&1; echo $?)"

# status.sh itself, with stand-ins for what it asks the host: the pictures
# clean-up line is there, and reads prune.log and prune-hold.
host="$work/host"
mkdir -p "$host/bin"
cp "$here/lib.sh" "$here/status.sh" "$host/"
echo "APP_ENV=production" >"$host/.env"
for name in podman systemctl curl free; do printf '#!/bin/bash\nexit 0\n' >"$host/bin/$name"; done
printf '#!/bin/bash\nshift\nexec "$@"\n' >"$host/bin/timeout"
chmod +x "$host/bin/"*
status_line() { PATH="$host/bin:$PATH" bash "$host/status.sh" 2>/dev/null </dev/null | grep 'pictures clean-up' | sed 's/ run [0-9]* [hd] ago/ run ago/'; }
echo '2026-12-18T14:15:00Z apply exit 0: expire ran' >"$host/prune.log"
check "status.sh shows the last clean-up" "OK         pictures clean-up: apply run ago, exit 0" "$(status_line)"
echo 'pending 2026-12-18T15:00:00Z' >"$host/prune-hold"
check "status.sh shows a waiting restore" "ATTENTION  pictures clean-up: apply run ago, exit 0; the database was restored: run prune-images.sh --apply" "$(status_line)"
# The home page's line, with a stand-in curl that gives this page.
echo "BUYGO_SITE_ORIGIN=https://example.org" >>"$host/.env"
preview_line() {
  printf '#!/bin/bash\ncat <<"EOF"\n%s\nEOF\nprintf 200\n' "$1" >"$host/bin/curl"
  PATH="$host/bin:$PATH" bash "$host/status.sh" 2>/dev/null </dev/null | grep 'preview tags' | awk '{ print $1 }'
}
check "status.sh: a page with its tags" "OK" "$(preview_line "$TAG")"
check "status.sh: a page without them" "ATTENTION" "$(preview_line '<html></html>')"

# The time of a log line.
check "iso_epoch of the reference time" "$NOW" "$(iso_epoch 2026-12-18T19:15:00Z)"
check "iso_epoch of a day that does not exist" "" "$(iso_epoch 2026-02-30T00:00:00Z)"
check "iso_epoch of a name" "" "$(iso_epoch buygo-20261218T191500Z.dump)"

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
