# shellcheck shell=bash
# Shared by deploy.sh, backup.sh, restore.sh, restore-images.sh and status.sh (sourced, in this folder).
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

# utc_epoch <year> <month> <day> <hour> <minute> <second>: the time as seconds
# since 1970 UTC. Fails for a date that does not exist or is before 1970. Plain
# arithmetic, because date(1) differs between GNU and BSD.
utc_epoch() {
  local y=$((10#$1)) m=$((10#$2)) d=$((10#$3)) hh=$((10#$4)) mm=$((10#$5)) ss=$((10#$6))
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

# backup_epoch <name>: the time in a dump's name (buygo-YYYYMMDDTHHMMSSZ.dump)
# as seconds since 1970 UTC. Fails for any other name and for a date that does
# not exist.
backup_epoch() {
  local re='^buygo-([0-9]{4})([0-9]{2})([0-9]{2})T([0-9]{2})([0-9]{2})([0-9]{2})Z\.dump$'
  [[ "$1" =~ $re ]] || return 1
  utc_epoch "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}" \
    "${BASH_REMATCH[4]}" "${BASH_REMATCH[5]}" "${BASH_REMATCH[6]}"
}

# iso_epoch <time>: the time of a log line (YYYY-MM-DDTHH:MM:SSZ, what log
# prints) as seconds since 1970 UTC. Fails for anything else.
iso_epoch() {
  local re='^([0-9]{4})-([0-9]{2})-([0-9]{2})T([0-9]{2}):([0-9]{2}):([0-9]{2})Z$'
  [[ "$1" =~ $re ]] || return 1
  utc_epoch "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}" \
    "${BASH_REMATCH[4]}" "${BASH_REMATCH[5]}" "${BASH_REMATCH[6]}"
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

# What status.sh judges. Each of these reads a log file (or is given a number)
# and prints lines that start with OK, ATTENTION or INFO; status.sh counts the
# ATTENTION ones. They take the time as an argument, so test-status.sh can fix
# it.
say_ok() { printf 'OK         %s\n' "$*"; }
say_attention() { printf 'ATTENTION  %s\n' "$*"; }
say_info() { printf 'INFO       %s\n' "$*"; }

# age_text <seconds>: "5 h", and "3 d" from two days on.
age_text() {
  if (($1 >= 172800)); then echo "$(($1 / 86400)) d"; else echo "$(($1 / 3600)) h"; fi
}

# judge_deployed <deployed.log>: the version of the last "ok" line; attention
# when there is none, or when the last attempt after it failed.
judge_deployed() {
  local ok last
  ok="$(awk '$3 == "ok" { last = $2 " " $1 } END { print last }' "$1" 2>/dev/null || true)"
  last="$(awk '$3 == "ok" || $3 ~ /^failed/ { last = $0 } END { print last }' "$1" 2>/dev/null || true)"
  if [ -z "$ok" ]; then
    say_attention "deployed version: no successful deployment in deployed.log"
  elif [[ "$last" == *" failed"* ]]; then
    say_attention "deployed version: ${ok% *}, but the last attempt failed: ${last%% *} ${last#* }"
  else
    say_ok "deployed version: ${ok% *} (deployed ${ok#* })"
  fi
}

# judge_backup <backup.log> <now>: the last "backup ok" line (attention when
# there is none or it is more than 36 hours old) and the FAILED lines of the
# last 14 days, which cover "backup FAILED" and "clean-up of old backups
# FAILED" (attention when there is one).
judge_backup() {
  local last name when age failed=0 latest="" line ts rest
  last="$(awk '$2 == "backup" && $3 == "ok:" { last = $1 " " $4 } END { print last }' "$1" 2>/dev/null || true)"
  when=""
  if [ -n "$last" ]; then when="$(iso_epoch "${last%% *}")" || when=""; fi
  if [ -z "$when" ]; then
    say_attention "last backup: none in backup.log"
  else
    name="${last#* }"
    age=$(($2 - when))
    if ((age > 36 * 3600)); then
      say_attention "last backup: $name, $(age_text "$age") ago (more than 36 h)"
    else
      say_ok "last backup: $name, $(age_text "$age") ago"
    fi
  fi
  if [ -r "$1" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
      ts="${line%% *}"
      rest="${line#* }"
      case "$rest" in
        "backup FAILED"* | "clean-up of old backups FAILED"*) ;;
        *) continue ;;
      esac
      when="$(iso_epoch "$ts")" || continue
      if (($2 - when <= 14 * 86400)); then
        failed=$((failed + 1))
        latest="$ts"
      fi
    done <"$1"
  fi
  if ((failed > 0)); then
    say_attention "backup failures in the last 14 days: $failed (latest $latest)"
  else
    say_ok "backup failures in the last 14 days: 0"
  fi
}

# judge_cloudflare <cloudflare-ips.log> <now>: the weekly job's last line.
# Attention when it failed or was refused, when there is no line, or when it is
# older than 9 days. "skipped" means the firewall is not in cloudflare mode
# (the job looks at the firewall as root, which this script cannot), so then
# the age is not judged.
judge_cloudflare() {
  local line ts word when age
  line="$(tail -n 1 "$1" 2>/dev/null || true)"
  if [ -z "$line" ]; then
    say_attention "Cloudflare addresses: no run in cloudflare-ips.log"
    return 0
  fi
  ts="${line%% *}"
  word="${line#* }"
  word="${word%%[:( ]*}"
  when="$(iso_epoch "$ts")" || {
    say_attention "Cloudflare addresses: last line unreadable: $line"
    return 0
  }
  age=$(($2 - when))
  case "$word" in
    failed | refused) say_attention "Cloudflare addresses: $(age_text "$age") ago: ${line#* }" ;;
    skipped) say_ok "Cloudflare addresses: $(age_text "$age") ago: ${line#* }" ;;
    *)
      if ((age > 9 * 86400)); then
        say_attention "Cloudflare addresses: last run $(age_text "$age") ago (more than 9 d): ${line#* }"
      else
        say_ok "Cloudflare addresses: $(age_text "$age") ago: ${line#* }"
      fi
      ;;
  esac
}

# judge_container <name> <podman's status text, empty when there is none>.
judge_container() {
  case "$2" in
    "") say_attention "container $1: not found" ;;
    *"(unhealthy)"* | *"(starting)"*) say_attention "container $1: $2" ;;
    Up*) say_ok "container $1: $2" ;;
    *) say_attention "container $1: $2" ;;
  esac
}

# judge_unit <unit> <ActiveState> <NRestarts>: a unit that is not active, or
# that systemd restarted since it was started, is attention.
judge_unit() {
  if [ "$2" != active ]; then
    say_attention "unit $1: ${2:-unknown}"
  elif [[ "$3" =~ ^[0-9]+$ ]] && (($3 == 0)); then
    say_ok "unit $1: active, 0 restarts"
  else
    say_attention "unit $1: active, ${3:-unknown} restart(s) since it was started"
  fi
}

# judge_disk <what> <percent used>: attention at 80 or more.
judge_disk() {
  if [[ "$2" =~ ^[0-9]+$ ]] && (($2 < 80)); then
    say_ok "disk $1: $2% used"
  else
    say_attention "disk $1: ${2:-unknown}% used (80 or more, or unreadable)"
  fi
}

# judge_site <origin> <http status>: the health URL must answer 200.
judge_site() {
  if [ "$2" = 200 ]; then
    say_ok "site: $1/api/health answers 200"
  else
    say_attention "site: $1/api/health answers ${2:-nothing} (expected 200)"
  fi
}

# judge_certificate <days left> [<fewest days, 14 when not given>]: attention
# under that, or when unreadable.
judge_certificate() {
  local min="${2:-14}"
  if [[ "$1" =~ ^-?[0-9]+$ ]] && (($1 >= min)); then
    say_ok "certificate: $1 days left"
  else
    say_attention "certificate: ${1:-unreadable} days left (under $min, or unreadable)"
  fi
}
