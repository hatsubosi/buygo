#!/bin/bash
# Tests which lines of .env deploy.sh and check-settings.sh refuse (lib.sh:
# check_env_lines), and that a refusal never prints a value. Needs only bash 3.2
# or later; no host, no podman.
#
#   bash deploy/test-env-lines.sh
#
# Not covered: what the API says about the values (admin check-config has Go
# tests of its own) and the podman call (run_check): the rehearsal covers them.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-env-lines-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT
# lib.sh wants a production .env in the current folder; nothing in it is used.
echo "APP_ENV=production" >"$work/.env"
cd "$work" || exit 1
# shellcheck source=lib.sh
. "$here/lib.sh"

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

# verdict <text of a .env>: check_env_lines' output, then "refused" or "fine".
verdict() {
  local out
  printf '%s' "$1" >lines.env
  if out="$(check_env_lines lines.env)"; then
    echo "fine"
  else
    printf '%s\nrefused' "$out"
  fi
}

check "the production template, as it is" fine "$(
  if check_env_lines "$here/.env.production.example" >/dev/null; then echo fine; else echo refused; fi
)"

# Every name the template mentions, also in the lines that are commented out,
# is one a container reads or the scripts know.
names="$(sed -nE 's/^#? ?([A-Z][A-Z0-9_]*)=.*/\1/p' "$here/.env.production.example" "$here/.env.example" | sort -u)"
unknown=""
# BUYGO_SITE_PORT and the like are the local stack's (docker-compose.yml).
local_only=" BUYGO_SITE_PORT BUYGO_STORAGE_PORT DB_PUBLISH_PORT "
for name in $names; do
  case "$KNOWN_SETTINGS$SET_BY_DEPLOY$local_only" in
    *" $name "*) ;;
    *) unknown="$unknown $name" ;;
  esac
done
check "every name in the templates is known" "" "${unknown# }"

check "a good file" fine "$(verdict $'APP_ENV=production\nDB_USER=buygo\nDB_PASSWORD=\nBUYGO_S3_REGION=auto\n')"
check "comments and blank lines" fine "$(verdict $'# a comment\n\n   \n  # indented comment\nDB_USER=buygo\n')"
check "no newline at the end" fine "$(verdict 'DB_USER=buygo')"
check "an empty file" fine "$(verdict '')"
check "an empty value" fine "$(verdict $'DB_PASSWORD=\n')"
check "a value with = # and spaces in it" fine "$(verdict $'DB_PASSWORD=a=b # c d\n')"

check "a typo in the name" $'line 2: BUYGO_DISCORD_CLIENT_SECERT is not a setting any container reads (a typo?)\nrefused' \
  "$(verdict $'DB_USER=buygo\nBUYGO_DISCORD_CLIENT_SECERT=x\n')"
check "a lower-case name" $'line 1: is not NAME=value with an upper-case NAME (a lower-case name, a space or export in front, or no =); the line would be ignored\nrefused' \
  "$(verdict $'db_user=buygo\n')"
check "a space in front" $'line 1: is not NAME=value with an upper-case NAME (a lower-case name, a space or export in front, or no =); the line would be ignored\nrefused' \
  "$(verdict $' DB_USER=buygo\n')"
check "export in front" $'line 1: is not NAME=value with an upper-case NAME (a lower-case name, a space or export in front, or no =); the line would be ignored\nrefused' \
  "$(verdict $'export DB_USER=buygo\n')"
check "spaces around =" $'line 1: is not NAME=value with an upper-case NAME (a lower-case name, a space or export in front, or no =); the line would be ignored\nrefused' \
  "$(verdict $'DB_USER = buygo\n')"
check "no =" $'line 1: is not NAME=value with an upper-case NAME (a lower-case name, a space or export in front, or no =); the line would be ignored\nrefused' \
  "$(verdict $'DB_USER\n')"
check "a Windows line ending" $'line 1: ends with a carriage return (a Windows line ending); save the file with Unix line endings\nrefused' \
  "$(verdict $'DB_USER=buygo\r\n')"
check "set by deploy.sh itself" $'line 1: DB_HOST is set by deploy.sh itself; remove it from .env\nrefused' \
  "$(verdict $'DB_HOST=localhost\n')"
check "BUYGO_TRUSTED_PROXY too" $'line 1: BUYGO_TRUSTED_PROXY is set by deploy.sh itself; remove it from .env\nrefused' \
  "$(verdict $'BUYGO_TRUSTED_PROXY=true\n')"
check "PORT" $'line 1: PORT is set by deploy.sh itself; remove it from .env\nrefused' \
  "$(verdict $'PORT=9000\n')"

check "every fault is listed, in order" $'line 1: is not NAME=value with an upper-case NAME (a lower-case name, a space or export in front, or no =); the line would be ignored\nline 3: RATE_LIMIT_RSP is not a setting any container reads (a typo?)\nline 4: ends with a carriage return (a Windows line ending); save the file with Unix line endings\nrefused' \
  "$(verdict $'x=1\nDB_USER=buygo\nRATE_LIMIT_RSP=5\nDB_NAME=buygo\r\n')"

# A refusal says where, never what: a secret on a broken line stays off the screen.
out="$(verdict $'db_password=FAKE-SECRET-VALUE\nBUYGO_COOKIE_KEYY=FAKE-SECRET-VALUE\nFAKE-SECRET-VALUE\nexport DB_PASSWORD=FAKE-SECRET-VALUE\r\n')"
case "$out" in
  *FAKE-SECRET*) check "no value in the output" "no value" "a value was printed: $out" ;;
  *) check "no value in the output" "no value" "no value" ;;
esac

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
