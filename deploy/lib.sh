# Shared by deploy.sh, backup.sh and restore.sh (sourced, in this folder).
# Settings come from .env here, or from the file BUYGO_ENV_FILE names
# (an absolute path). COMPOSE_FILE in it says which compose file is meant.
export BUYGO_ENV_FILE="${BUYGO_ENV_FILE:-$PWD/.env}"
if [ ! -r "$BUYGO_ENV_FILE" ]; then
  echo "Cannot read $BUYGO_ENV_FILE. See deploy/README.md." >&2
  exit 1
fi

compose() { docker compose --env-file "$BUYGO_ENV_FILE" "$@"; }

log() { echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*"; }

# is_backup <file>: whether it is a whole dump of this application's database.
is_backup() {
  local list
  list="$(compose exec -T db pg_restore --list <"$1")" && [[ "$list" == *"TABLE DATA public users "* ]]
}

# The local compose file builds images and has its own database: these scripts
# are only for the production one.
case "$(compose config --services 2>/dev/null)" in
  *web*) ;;
  *)
    echo "COMPOSE_FILE=docker-compose.prod.yml is missing in $BUYGO_ENV_FILE, or the file is incomplete:" >&2
    compose config --quiet >&2 || true
    exit 1
    ;;
esac
