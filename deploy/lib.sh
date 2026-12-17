# shellcheck shell=bash
# Shared by deploy.sh, backup.sh and restore.sh (sourced, in this folder).
# Settings come from .env here, one NAME=value per line, taken literally: no
# quotes, no expansion.

# systemctl --user needs it; cron does not set it.
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"

if [ ! -r .env ]; then
  echo "Cannot read $PWD/.env. See deploy/README.md." >&2
  exit 1
fi

# setting <NAME>: its value in .env, empty when it is not there.
setting() { sed -n "s/^$1=//p" .env | tail -n 1; }

# need <NAME>...: stops when one of them has no value.
need() {
  local name
  for name in "$@"; do
    if [ -z "$(setting "$name")" ]; then
      echo "$name is missing in $PWD/.env" >&2
      exit 1
    fi
  done
}

quoted="$(sed -nE "s/^([A-Z][A-Z0-9_]*)=[\"'].*/\1/p" .env | xargs)"
if [ -n "$quoted" ]; then
  echo "Remove the quotes in $PWD/.env, they would become part of the value: $quoted" >&2
  exit 1
fi

# The local stack has its own database: these scripts are only for production.
if [ "$(setting APP_ENV)" != production ]; then
  echo "APP_ENV is not production in $PWD/.env" >&2
  exit 1
fi

log() { echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*"; }

# in_db <command>: runs a shell command in the database container.
in_db() { podman exec -i buygo-db sh -c "$1"; }

# dump: the whole database, compressed (pg_dump's custom format), to stdout.
# shellcheck disable=SC2016 # for the shell in the container
dump() { in_db 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom' </dev/null; }

# is_backup <file>: whether it is a whole dump of this application's database.
is_backup() {
  local list
  list="$(in_db 'pg_restore --list' <"$1")" && [[ "$list" == *"TABLE DATA public users "* ]]
}
