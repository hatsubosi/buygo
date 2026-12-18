# shellcheck shell=bash
# Shared by deploy.sh, backup.sh, restore.sh and restore-images.sh (sourced, in this folder).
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

# own_storage: whether the images are kept on this host (quadlet/buygo-storage)
# instead of in R2.
own_storage() { [ "$(setting BUYGO_S3_ENDPOINT)" = http://storage:8333 ]; }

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

# backup_epoch <name>: the time in a dump's name (buygo-YYYYMMDDTHHMMSSZ.dump)
# as seconds since 1970 UTC. Fails for any other name and for a date that does
# not exist. Plain arithmetic, because date(1) differs between GNU and BSD.
backup_epoch() {
  local re='^buygo-([0-9]{4})([0-9]{2})([0-9]{2})T([0-9]{2})([0-9]{2})([0-9]{2})Z\.dump$'
  [[ "$1" =~ $re ]] || return 1
  local y=$((10#${BASH_REMATCH[1]})) m=$((10#${BASH_REMATCH[2]})) d=$((10#${BASH_REMATCH[3]}))
  local hh=$((10#${BASH_REMATCH[4]})) mm=$((10#${BASH_REMATCH[5]})) ss=$((10#${BASH_REMATCH[6]}))
  local last=31
  case "$m" in
    4 | 6 | 9 | 11) last=30 ;;
    2)
      last=28
      if ((y % 4 == 0 && (y % 100 != 0 || y % 400 == 0))); then last=29; fi
      ;;
  esac
  ((y >= 1970 && m >= 1 && m <= 12 && d >= 1 && d <= last && hh < 24 && mm < 60 && ss < 60)) || return 1
  # Days since 1970-01-01 from the calendar date (Howard Hinnant's algorithm).
  if ((m <= 2)); then y=$((y - 1)); fi
  local era=$((y / 400)) yoe=$((y % 400))
  local doy=$(((153 * (m > 2 ? m - 3 : m + 9) + 2) / 5 + d - 1))
  local days=$((era * 146097 + yoe * 365 + yoe / 4 - yoe / 100 + doy - 719468))
  echo $((days * 86400 + hh * 3600 + mm * 60 + ss))
}

# expired_backups <now>: reads object names, one per line, and prints the
# dumps made more than 14 days before <now> (seconds since 1970). Anything that
# is not exactly a dump's name is skipped, so it is never deleted; so is a dump
# dated after <now>.
expired_backups() {
  local name when
  while IFS= read -r name; do
    when="$(backup_epoch "$name")" || continue
    if (($1 - when > 14 * 86400)); then echo "$name"; fi
  done
}

# backup_settings: where the backups go, as the variables aws-cli reads, and
# BUCKET. The endpoint is the images' one unless it has its own; with
# own_storage it must, or a lost disk takes the backups along.
backup_settings() {
  need BUYGO_S3_ENDPOINT BUYGO_BACKUP_S3_BUCKET BUYGO_BACKUP_S3_ACCESS_KEY_ID BUYGO_BACKUP_S3_SECRET_ACCESS_KEY
  BUCKET="$(setting BUYGO_BACKUP_S3_BUCKET)"
  AWS_ACCESS_KEY_ID="$(setting BUYGO_BACKUP_S3_ACCESS_KEY_ID)"
  AWS_SECRET_ACCESS_KEY="$(setting BUYGO_BACKUP_S3_SECRET_ACCESS_KEY)"
  AWS_ENDPOINT_URL="$(setting BUYGO_BACKUP_S3_ENDPOINT)"
  AWS_DEFAULT_REGION="$(setting BUYGO_BACKUP_S3_REGION)"
  if own_storage; then
    case "$AWS_ENDPOINT_URL" in
      "" | *//storage:* | *//localhost* | *//127.*)
        echo "BUYGO_BACKUP_S3_ENDPOINT must be on another machine: the images are kept on this one" >&2
        exit 1
        ;;
    esac
  else
    AWS_ENDPOINT_URL="${AWS_ENDPOINT_URL:-$(setting BUYGO_S3_ENDPOINT)}"
    AWS_DEFAULT_REGION="${AWS_DEFAULT_REGION:-$(setting BUYGO_S3_REGION)}"
  fi
  AWS_DEFAULT_REGION="${AWS_DEFAULT_REGION:-auto}"
  export BUCKET AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_ENDPOINT_URL AWS_DEFAULT_REGION
}

# copy_images here backup | copy_images backup here: the images one side lacks.
# A stored image never changes, so one that is there is left alone.
copy_images() (
  need BUYGO_S3_BUCKET BUYGO_S3_ACCESS_KEY_ID BUYGO_S3_SECRET_ACCESS_KEY
  backup_settings
  # rclone's settings for the two sides; -e NAME keeps the keys out of the
  # process list.
  export RCLONE_CONFIG_HERE_TYPE=s3 RCLONE_CONFIG_HERE_PROVIDER=Other
  RCLONE_CONFIG_HERE_ENDPOINT="$(setting BUYGO_S3_ENDPOINT)"
  RCLONE_CONFIG_HERE_ACCESS_KEY_ID="$(setting BUYGO_S3_ACCESS_KEY_ID)"
  RCLONE_CONFIG_HERE_SECRET_ACCESS_KEY="$(setting BUYGO_S3_SECRET_ACCESS_KEY)"
  export RCLONE_CONFIG_HERE_ENDPOINT RCLONE_CONFIG_HERE_ACCESS_KEY_ID RCLONE_CONFIG_HERE_SECRET_ACCESS_KEY
  export RCLONE_CONFIG_BACKUP_TYPE=s3 RCLONE_CONFIG_BACKUP_PROVIDER=Other
  export RCLONE_CONFIG_BACKUP_ENDPOINT="$AWS_ENDPOINT_URL" RCLONE_CONFIG_BACKUP_REGION="$AWS_DEFAULT_REGION"
  export RCLONE_CONFIG_BACKUP_ACCESS_KEY_ID="$AWS_ACCESS_KEY_ID" RCLONE_CONFIG_BACKUP_SECRET_ACCESS_KEY="$AWS_SECRET_ACCESS_KEY"
  # The key may be limited to this one bucket, so do not ask whether it exists.
  export RCLONE_S3_NO_CHECK_BUCKET=true
  local name side sides=() paths=()
  for name in $(compgen -e RCLONE_); do sides+=(-e "$name"); done
  for side in "$1" "$2"; do
    case "$side" in
      here) paths+=("here:$(setting BUYGO_S3_BUCKET)") ;;
      backup) paths+=("backup:$BUCKET/images") ;;
    esac
  done
  # --metadata: how long browsers may keep an image is stored with it.
  podman run --rm --quiet --pod buygo "${sides[@]}" docker.io/rclone/rclone:1.76.1 \
    copy --ignore-existing --metadata --log-level ERROR "${paths[@]}"
)
