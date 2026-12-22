#!/bin/bash
# Tests the optional ping of backup.sh (lib.sh: backup_ping): with
# BUYGO_BACKUP_PING_URL unset nothing is requested; a finished backup requests
# the address, a failed one requests it with /fail added; a receiver that is
# down or answers 500 changes nothing about how the backup ends, and the
# address (it holds a secret) never appears in the output. Needs bash 3.2 or
# later, curl and python3; no host, no podman, no bucket.
#
#   bash deploy/test-backup-ping.sh
#
# The seam is the PATH: backup.sh runs unchanged from a copy of deploy/ in a
# temporary folder, with a stand-in `podman` first on PATH that answers what
# backup.sh asks it (a dump, its listing, the upload, the bucket listing). The
# receiver is a python3 http.server on 127.0.0.1 on a free port that the
# kernel picks; it writes one line per request to a file. Only http:// to
# 127.0.0.1 or localhost is accepted besides https:// (backup_ping), which is
# what lets this test use a local receiver.
#
# Not covered: a real bucket, and a real dead-man's-switch service.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-backup-ping-test.XXXXXX")"
receiver=""
cleanup() {
  if [ -n "$receiver" ]; then
    kill "$receiver" 2>/dev/null
    wait "$receiver" 2>/dev/null
  fi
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

# A copy of the scripts, with the stand-in for podman in bin/.
mkdir -p "$work/deploy" "$work/bin"
cp "$here/backup.sh" "$here/lib.sh" "$work/deploy/"
cat >"$work/bin/podman" <<'EOF'
#!/bin/bash
# What backup.sh asks podman, answered without a database or a bucket. FAKE=
# dump makes the dump fail, FAKE=upload makes the upload fail.
args="$*"
case "$1" in
  exec)
    case "$args" in
      *pg_dump*) [ "${FAKE:-}" != dump ] || exit 1; echo PGDMP ;;
      *pg_restore*) cat >/dev/null; echo "1; 1259 16385 TABLE DATA public users postgres" ;;
    esac
    ;;
  run)
    cat >/dev/null
    case "$args" in
      *" s3 cp "*) [ "${FAKE:-}" != upload ] || exit 1 ;;
    esac
    ;;
esac
exit 0
EOF
chmod +x "$work/bin/podman"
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
base_env() {
  printf '%s\n' APP_ENV=production BUYGO_S3_ENDPOINT=https://s3.example.invalid \
    BUYGO_BACKUP_S3_BUCKET=backups BUYGO_BACKUP_S3_ACCESS_KEY_ID=test-id BUYGO_BACKUP_S3_SECRET_ACCESS_KEY=test-secret
}

# The receiver. /bad answers 500, anything else 200. It prints its port on its
# first line, then logs each request path.
cat >"$work/receiver.py" <<'EOF'
import http.server
import sys

log = open(sys.argv[1], "a", buffering=1)


class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        log.write(self.path + "\n")
        self.send_response(500 if self.path.startswith("/bad") else 200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    do_POST = do_HEAD = do_GET

    def log_message(self, *args):
        pass


server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
open(sys.argv[2], "w").write(str(server.server_address[1]))
server.serve_forever()
EOF
requests="$work/requests"
: >"$requests"
python3 -I "$work/receiver.py" "$requests" "$work/port" &
receiver=$!
for _ in $(seq 1 50); do
  [ -s "$work/port" ] && break
  sleep 0.1
done
port="$(cat "$work/port")"
[[ "$port" =~ ^[0-9]+$ ]] || {
  echo "the receiver did not start"
  exit 1
}
# A port nothing listens on: the receiver's own, once it is stopped.
dead="$(python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')"

SECRET=tok-9f3a7c1d-secret

# backup <FAKE value> [ping URL]: runs backup.sh; prints "<exit status>" and
# leaves its output in $work/out.
backup() {
  { base_env; [ -z "${2:-}" ] || echo "BUYGO_BACKUP_PING_URL=$2"; } >"$work/deploy/.env"
  : >"$requests"
  PATH="$work/bin:$PATH" FAKE="$1" bash "$work/deploy/backup.sh" >"$work/out" 2>&1
  echo $?
}
# yesno <command>...: yes when the command succeeds, no when not.
yesno() { if "$@"; then echo yes; else echo no; fi; }
# seen: the paths the receiver was asked for, on one line.
seen() { tr '\n' ' ' <"$requests" | sed 's/ $//'; }
# leaked <string>: "yes" when the output holds it.
leaked() { yesno grep -qF -- "$1" "$work/out"; }

URL="http://127.0.0.1:$port/$SECRET"

check "unset: the backup succeeds" 0 "$(backup none)"
check "unset: no request" "" "$(seen)"
check "empty: the backup succeeds" 0 "$(backup none "")"
check "empty: no request" "" "$(seen)"

check "success: the backup succeeds" 0 "$(backup none "$URL")"
check "success: one request, to the address" "/$SECRET" "$(seen)"
check "success: the address is not printed" no "$(leaked "$SECRET")"

check "a trailing slash is not doubled" 0 "$(backup none "$URL/")"
check "a trailing slash: one request, to the address" "/$SECRET" "$(seen)"
check "a trailing slash: a failure goes to /fail" 1 "$(backup upload "$URL/")"
check "a trailing slash: one request, to /fail" "/$SECRET/fail" "$(seen)"

check "failed upload: the backup fails as before" 1 "$(backup upload "$URL")"
check "failed upload: one request, to /fail" "/$SECRET/fail" "$(seen)"
check "failed upload: the address is not printed" no "$(leaked "$SECRET")"
check "failed upload: still says the backup failed" yes "$(yesno grep -q 'backup FAILED' "$work/out")"

check "failed dump: the backup fails as before" 1 "$(backup dump "$URL")"
check "failed dump: one request, to /fail" "/$SECRET/fail" "$(seen)"

check "failed without a ping address: as before" 1 "$(backup upload)"
check "failed without a ping address: no request" "" "$(seen)"

# The receiver answers 500, or is not there: the backup ends as it would have.
check "a 500: a good backup still succeeds" 0 "$(backup none "http://127.0.0.1:$port/bad/$SECRET")"
check "a 500: the address is not printed" no "$(leaked "$SECRET")"
check "a 500: says the ping failed" yes "$(yesno grep -q 'backup ping failed' "$work/out")"
check "a 500: it was tried three times" "/bad/$SECRET /bad/$SECRET /bad/$SECRET" "$(seen)"
check "a 500: a failed backup still fails" 1 "$(backup upload "http://127.0.0.1:$port/bad/$SECRET")"

kill "$receiver" 2>/dev/null
wait "$receiver" 2>/dev/null
receiver=""
DEAD="http://127.0.0.1:$port/$SECRET"
check "receiver down: a good backup still succeeds" 0 "$(backup none "$DEAD")"
check "receiver down: the address is not printed" no "$(leaked "$SECRET")"
check "receiver down: says the ping failed" yes "$(yesno grep -q 'backup ping failed' "$work/out")"
check "receiver down: a failed backup still fails" 1 "$(backup upload "$DEAD")"
check "receiver down: the address is not printed (failure)" no "$(leaked "$SECRET")"
check "a port nobody listens on: still succeeds" 0 "$(backup none "http://127.0.0.1:$dead/$SECRET")"

# Addresses that are refused: nothing is requested, nothing is echoed.
python3 -I "$work/receiver.py" "$requests" "$work/port2" &
receiver=$!
for _ in $(seq 1 50); do
  [ -s "$work/port2" ] && break
  sleep 0.1
done
port2="$(cat "$work/port2")"
refused() { # <description> <value>
  check "$1: the backup succeeds" 0 "$(backup none "$2")"
  check "$1: no request" "" "$(seen)"
  check "$1: the value is not printed" no "$(leaked "$SECRET")"
  check "$1: says why" yes "$(yesno grep -q 'not pinging' "$work/out")"
}
refused "http to another host" "http://example.com/$SECRET"
refused "http to a name that starts with localhost" "http://localhost.example.com/$SECRET"
refused "ftp" "ftp://example.com/$SECRET"
refused "no scheme" "example.com/$SECRET"
refused "a space" "https://example.com/a b/$SECRET"
refused "a double quote" "https://example.com/\"$SECRET"
refused "a backslash" "https://example.com/\\$SECRET"
refused "a query" "https://example.com/$SECRET?x=1"
refused "a fragment" "https://example.com/$SECRET#x"
refused "only a scheme" "https://"
# A local http address with a port, and localhost by name, are accepted.
check "http://localhost is accepted" 0 "$(backup none "http://localhost:$port2/$SECRET")"
check "http://localhost: one request" "/$SECRET" "$(seen)"

# The setting is known, and it stays out of the API's settings.
mkdir "$work/lib"
cp "$here/lib.sh" "$work/lib/"
{ base_env; echo "BUYGO_BACKUP_PING_URL=https://hc.example.invalid/$SECRET"; } >"$work/lib/.env"
echo "10.0.0.0/8" >"$work/lib/cloudflare-ips.txt"
(
  cd "$work/lib" || exit 1
  # shellcheck source=lib.sh
  . ./lib.sh
  printf 'DB_USER=u\nDB_NAME=n\nDB_PASSWORD=p\nBUYGO_SITE_ORIGIN=https://x.example\nBUYGO_IMAGE_PUBLIC_BASE_URL=https://i.example\n' >>.env
  if check_env_lines .env >out.lines 2>&1; then echo "lines ok"; else echo "lines refused"; fi
  write_env env >/dev/null 2>&1
  for f in env/api.env env/web.env env/db.env; do
    if grep -q PING "$f"; then echo "$f has it"; fi
  done
) >"$work/lib.result"
check "check_env_lines accepts the name" "lines ok" "$(sed -n 1p "$work/lib.result")"
check "no container's env file gets it" "" "$(grep 'has it' "$work/lib.result")"
check "the config check's file is written" yes "$(yesno test -s "$work/lib/env/api.env")"

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
