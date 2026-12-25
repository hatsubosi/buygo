# shellcheck shell=bash
# Shared by deploy.sh, check-settings.sh, backup.sh, restore.sh, restore-images.sh, prune-images.sh and
# status.sh (sourced, in this folder).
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

# ops_lock <seconds>: one of backup.sh, restore.sh, restore-images.sh and
# prune-images.sh at a time. Waits that long for the others (0: not at all),
# then stops (exit 1). The lock is this shell's until it ends. podman gets it
# closed, so that nothing podman leaves running keeps it (in a subshell: a
# `9>&-` on the command leaves a copy open in the macOS bash the tests run on).
ops_lock() {
  local got=yes
  exec 9>>.ops.lock
  if ! flock -n 9; then
    got=""
    if [ "$1" != 0 ]; then
      echo "Waiting, up to $1 s, for the backup, restore or picture clean-up that is running ($PWD/.ops.lock) ..." >&2
      if flock -w "$1" 9; then got=yes; fi
    fi
  fi
  if [ -z "$got" ]; then
    echo "A backup, a restore or a picture clean-up is running ($PWD/.ops.lock); try again when it has ended." >&2
    exit 1
  fi
  # shellcheck disable=SC2032,SC2329 # stands in for podman in the scripts that lock; list_images (no lock) means the binary
  podman() (
    exec 9>&-
    command podman "$@"
  )
}

# registry: where the images come from.
registry() {
  local value
  value="$(setting BUYGO_IMAGE_REGISTRY)"
  echo "${value:-ghcr.io/hatsubosi}"
}

# require_settings: the settings every deployment needs, and the one rule
# about keeping the images on this host. Stops (exit 1) when they are not met.
require_settings() {
  need BUYGO_SITE_ORIGIN BUYGO_S3_ENDPOINT BUYGO_IMAGE_PUBLIC_BASE_URL DB_USER DB_NAME DB_PASSWORD
  if own_storage && [ "$(setting BUYGO_IMAGE_PUBLIC_BASE_URL)" != "$(setting BUYGO_SITE_ORIGIN)/images" ]; then
    echo "With BUYGO_S3_ENDPOINT=http://storage:8333, BUYGO_IMAGE_PUBLIC_BASE_URL must be BUYGO_SITE_ORIGIN followed by /images" >&2
    exit 1
  fi
}

# The names a line in .env may have: what the API reads (docs/algorithms.md,
# A-13), what the backup scripts read, and BUYGO_IMAGE_REGISTRY. A name that
# is not here reaches no container, so the line would do nothing.
KNOWN_SETTINGS=" APP_ENV BUYGO_SITE_ORIGIN BUYGO_CONTACT_URL BUYGO_COOKIE_KEY BUYGO_DEFAULT_TIME_ZONE "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_DEV_LOGIN BUYGO_DISCORD_CLIENT_ID BUYGO_DISCORD_CLIENT_SECRET "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_LINE_CLIENT_ID BUYGO_LINE_CLIENT_SECRET BUYGO_GOOGLE_CLIENT_ID BUYGO_GOOGLE_CLIENT_SECRET "
KNOWN_SETTINGS="${KNOWN_SETTINGS}DB_USER DB_NAME DB_PASSWORD DB_SSLMODE DB_MAX_OPEN_CONNS BUYGO_DB_LOG_LEVEL "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_SMTP_HOST BUYGO_SMTP_PORT BUYGO_SMTP_USERNAME BUYGO_SMTP_PASSWORD "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_MAIL_FROM BUYGO_MAIL_DAILY_LIMIT "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_DISCORD_WEBHOOKS BUYGO_DISCORD_WEBHOOK_BASE "
KNOWN_SETTINGS="${KNOWN_SETTINGS}RATE_LIMIT_RPS RATE_LIMIT_BURST BUYGO_S3_ENDPOINT BUYGO_S3_REGION BUYGO_S3_BUCKET "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_S3_ACCESS_KEY_ID BUYGO_S3_SECRET_ACCESS_KEY BUYGO_IMAGE_PUBLIC_BASE_URL "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_BACKUP_S3_BUCKET BUYGO_BACKUP_S3_ACCESS_KEY_ID BUYGO_BACKUP_S3_SECRET_ACCESS_KEY "
KNOWN_SETTINGS="${KNOWN_SETTINGS}BUYGO_BACKUP_S3_ENDPOINT BUYGO_BACKUP_S3_REGION BUYGO_BACKUP_PING_URL BUYGO_IMAGE_REGISTRY "
# Names deploy.sh sets itself for the API, replacing whatever .env says.
SET_BY_DEPLOY=" DB_HOST DB_PORT BUYGO_TRUSTED_PROXY PORT "

# check_env_lines <file>: prints one line for each line of the file that
# write_env would drop or that no container uses: not NAME=value with an
# upper-case NAME (a lower-case name, a space or `export` in front, no `=`), a
# carriage return at the end (a Windows line ending: it would become part of
# the value), or a name nothing reads (a typo). Blank lines and lines that
# start with # (after any spaces) are fine. It never prints a line's value, only its number and
# its name. Fails when it printed anything.
check_env_lines() {
  local line n=0 name bad=0 name_re='^([A-Z][A-Z0-9_]*)='
  while IFS= read -r line || [ -n "$line" ]; do
    n=$((n + 1))
    if [[ "$line" == *$'\r' ]]; then
      echo "line $n: ends with a carriage return (a Windows line ending); save the file with Unix line endings"
      bad=1
      line="${line%$'\r'}"
    fi
    if [[ -z "${line//[[:space:]]/}" || "$line" =~ ^[[:space:]]*# ]]; then continue; fi
    if ! [[ "$line" =~ $name_re ]]; then
      echo "line $n: is not NAME=value with an upper-case NAME (a lower-case name, a space or export in front, or no =); the line would be ignored"
      bad=1
      continue
    fi
    name="${BASH_REMATCH[1]}"
    case "$SET_BY_DEPLOY" in
      *" $name "*)
        echo "line $n: $name is set by deploy.sh itself; remove it from .env"
        bad=1
        continue
        ;;
    esac
    case "$KNOWN_SETTINGS" in
      *" $name "*) ;;
      *)
        echo "line $n: $name is not a setting any container reads (a typo?)"
        bad=1
        ;;
    esac
  done <"$1"
  return "$bad"
}

# write_env <folder>: each container gets only the settings it needs, written
# to <folder>/{db,api,web,storage}.env (storage only when the images are kept
# on this host). The API never gets the keys of the backup bucket.
write_env() (
  local list=/etc/buygo/cloudflare-ips.txt
  # Cloudflare's addresses, which Caddy trusts to name the visitor: the host's
  # list, which root keeps current and the firewall uses too, wins. This
  # version's copy is older or the same; it only serves a host that has none.
  [ -r "$list" ] || list=cloudflare-ips.txt
  umask 077
  mkdir -p "$1"
  {
    echo "POSTGRES_USER=$(setting DB_USER)"
    echo "POSTGRES_DB=$(setting DB_NAME)"
    echo "POSTGRES_PASSWORD=$(setting DB_PASSWORD)"
  } >"$1/db.env"
  {
    grep -E '^[A-Z][A-Z0-9_]*=' .env |
      grep -vE '^(BUYGO_BACKUP_[A-Z0-9_]*|BUYGO_IMAGE_REGISTRY|DB_HOST|DB_PORT|BUYGO_TRUSTED_PROXY)='
    echo "DB_HOST=db"
    echo "DB_PORT=5432"
    # Exactly one reverse proxy (Caddy) sits in front of the API. It passes on
    # the visitor's address, not Cloudflare's (site.conf).
    echo "BUYGO_TRUSTED_PROXY=true"
  } >"$1/api.env"
  {
    echo "BUYGO_SITE_ORIGIN=$(setting BUYGO_SITE_ORIGIN)"
    echo "BUYGO_IMAGE_PUBLIC_BASE_URL=$(setting BUYGO_IMAGE_PUBLIC_BASE_URL)"
    # Set, it makes Caddy answer /images/ from the storage here (site.conf).
    ! own_storage || echo "BUYGO_IMAGE_BUCKET=$(setting BUYGO_S3_BUCKET)"
    echo "CLOUDFLARE_IPS=$(grep -v '^#' "$list" | xargs)"
  } >"$1/web.env"
  ! own_storage || {
    echo "AWS_ACCESS_KEY_ID=$(setting BUYGO_S3_ACCESS_KEY_ID)"
    echo "AWS_SECRET_ACCESS_KEY=$(setting BUYGO_S3_SECRET_ACCESS_KEY)"
  } >"$1/storage.env"
)

# run_check <api env file> <api image>: the image's `admin check-config` with
# exactly the file the API container would get, in a throw-away container with
# no network, no volume and no capability. Prints what the command prints.
# Returns 0 when the settings are fine, 1 when they are refused, 2 when the
# check could not run at all (no image, no podman). An image older than the
# command has none: that is a note, and 0, so that going back to an older
# version is still possible.
run_check() {
  local out status=0
  out="$(podman run --rm --network none --cap-drop all --read-only --env-file "$1" "$2" admin check-config 2>&1 </dev/null)" || status=$?
  if [ "$status" != 0 ] && [[ "$out" == *"unknown command"*"check-config"* ]]; then
    echo "NOTE: this version has no settings check; going on without it." >&2
    return 0
  fi
  printf '%s\n' "$out"
  if [ "$status" = 0 ]; then
    return 0
  elif [ "$status" = 1 ]; then
    return 1
  fi
  return 2
}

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

# How long a dump is kept in the backup bucket. backup.sh deletes the older
# ones, and prune_last_backup relies on it: the 15 days of pruneBackupAfter
# (api/internal/service/image_prune.go) assume at most 14 here, so with more
# nothing is deleted from trash/ until that constant is raised too.
BACKUP_KEEP_DAYS=14

# expired_backups <now>: reads object names, one per line, and prints the
# dumps made more than BACKUP_KEEP_DAYS days before <now> (seconds since 1970). Anything that
# is not exactly a dump's name is skipped, so it is never deleted; so is a dump
# dated after <now>.
expired_backups() {
  local name when
  while IFS= read -r name; do
    when="$(backup_epoch "$name")" || continue
    if (($1 - when > BACKUP_KEEP_DAYS * 86400)); then echo "$name"; fi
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

# aws_s3 <arguments>: the aws-cli's s3 command against the backup bucket, after
# backup_settings; reads standard input, so give it one it may have.
# -e NAME alone passes the value from here, so no key shows in the process list.
# R2 does not take the checksums newer CLIs add on their own.
aws_s3() {
  podman run --rm -i \
    -e BUCKET -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_DEFAULT_REGION -e AWS_ENDPOINT_URL \
    -e AWS_REQUEST_CHECKSUM_CALCULATION=when_required -e AWS_RESPONSE_CHECKSUM_VALIDATION=when_required \
    "$AWS_CLI_IMAGE" s3 "$@"
}

# backup_ping ok|fail: when BUYGO_BACKUP_PING_URL is set, tells that address a
# backup finished (a request to it) or failed (a request to it followed by
# /fail), as dead-man's-switch services such as Healthchecks expect, so that
# someone hears when the backups stop. Unset or empty: does nothing, no network.
# Always returns 0: a ping that cannot be sent never changes how the backup
# ends. The address holds a secret token, so it is never printed (curl's own
# messages are dropped) and never put on a command line, where ps shows it: it
# goes to curl on its standard input. Only an https:// address, or http://
# to 127.0.0.1 or localhost (what test-backup-ping.sh listens on), made of the
# characters of a path only: no space, quote, backslash, ? or # (the failure
# address is this one with /fail added).
backup_ping() {
  local url suffix="" re='^https?://[A-Za-z0-9._~:/@!$&()*+,;=%-]+$' local_re='^http://(127\.0\.0\.1|localhost)([:/]|$)'
  url="$(setting BUYGO_BACKUP_PING_URL)"
  [ -n "$url" ] || return 0
  if ! [[ "$url" =~ $re ]] || { [[ "$url" == http://* ]] && ! [[ "$url" =~ $local_re ]]; }; then
    echo "backup ping: BUYGO_BACKUP_PING_URL is not an https:// address without spaces or quotes; not pinging" >&2
    return 0
  fi
  [ "$1" != fail ] || suffix=/fail
  # -q: no ~/.curlrc. Three tries in all, a few seconds each.
  if ! printf 'url = "%s%s"\n' "${url%/}" "$suffix" |
    curl -q -fsS --max-time 10 --retry 2 --retry-delay 2 --retry-connrefused -o /dev/null -K - >/dev/null 2>&1; then
    echo "backup ping failed ($1): the backup itself is not affected" >&2
  fi
  return 0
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
  # trash/ is what prune-images.sh is about to delete (README.md, 清掉沒人用的
  # 圖片): neither backed up nor brought back.
  podman run --rm --quiet --pod buygo "${sides[@]}" docker.io/rclone/rclone:1.76.1 \
    copy --ignore-existing --metadata --exclude 'trash/**' --log-level ERROR "${paths[@]}"
)

# The aws-cli image backup.sh and status.sh run the s3 commands with.
AWS_CLI_IMAGE=docker.io/amazon/aws-cli:2.44.2

# list_images <seconds>: the last two lines of `aws s3 ls --recursive
# --summarize` on the image bucket (the object count and the total size; the
# key names are never kept), asked of R2 or whatever S3 service BUYGO_S3_*
# names; with own_storage, of the storage container in the pod. Gives up after
# <seconds> (measured: 10 s asked, 10 s taken, with nothing left running).
# `timeout` sends SIGTERM to `podman run`, which passes it to the container's
# process 1; the aws-cli as process 1 has no handler for it and the kernel
# drops it, so without --init the listing ran on until the aws-cli gave up by
# itself (up to 181 s measured for a 60 s bound). --init makes process 1 a
# small program that passes SIGTERM on, and the container is removed (--rm).
# Exit status: 0, 64 when .env lacks the image bucket's settings, 124 when it
# ran out of time, 125 when podman could not run the image (it is never pulled
# here: the first backup does that), else the aws-cli's: with an endpoint that
# does not answer, the aws-cli may give up by itself before the bound (255).
# The keys go in as -e NAME, so they are in no process list, and nothing the
# aws-cli says is shown (it could name the bucket or the endpoint).
list_images() (
  local pod=()
  [ -n "$(setting BUYGO_S3_BUCKET)" ] && [ -n "$(setting BUYGO_S3_ACCESS_KEY_ID)" ] &&
    [ -n "$(setting BUYGO_S3_SECRET_ACCESS_KEY)" ] && [ -n "$(setting BUYGO_S3_ENDPOINT)" ] || exit 64
  AWS_ACCESS_KEY_ID="$(setting BUYGO_S3_ACCESS_KEY_ID)"
  AWS_SECRET_ACCESS_KEY="$(setting BUYGO_S3_SECRET_ACCESS_KEY)"
  AWS_ENDPOINT_URL="$(setting BUYGO_S3_ENDPOINT)"
  AWS_DEFAULT_REGION="$(setting BUYGO_S3_REGION)"
  AWS_DEFAULT_REGION="${AWS_DEFAULT_REGION:-auto}"
  export AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_ENDPOINT_URL AWS_DEFAULT_REGION
  if own_storage; then pod=(--pod buygo); fi
  # shellcheck disable=SC2033 # the podman binary: status.sh takes no lock
  timeout "$1" podman run --rm --init --pull=never ${pod[@]+"${pod[@]}"} \
    -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_DEFAULT_REGION -e AWS_ENDPOINT_URL \
    -e AWS_REQUEST_CHECKSUM_CALCULATION=when_required -e AWS_RESPONSE_CHECKSUM_VALIDATION=when_required \
    "$AWS_CLI_IMAGE" s3 ls "s3://$(setting BUYGO_S3_BUCKET)" --recursive --summarize </dev/null 2>/dev/null | tail -n 2
)

# The picture clean-up (prune-images.sh). `admin prune-images` deletes a
# trashed picture for good only when it is given --last-backup, so these decide
# when it may be given.
#
# The hold, prune-hold: one line, "pending <time>" from the moment restore.sh
# replaces the database, "applied <time>" once a prune-images.sh --apply has
# succeeded since. A restored database may use pictures that are in trash/;
# that run brings them back, and only backups made more than 15 days after it
# let anything be deleted again.

# write_hold <file> pending|applied: the hold, with the time now, on the disk
# before this returns (a power loss right after a restore must not lose it).
write_hold() (
  umask 077
  echo "$2 $(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$1.new" && mv -f "$1.new" "$1" && sync
)

# hold_since <file>: when a pending hold was written, as seconds since 1970.
# Prints nothing when the file does not say.
hold_since() {
  local content re='^pending (.*)$'
  if [ -f "$1" ] && [ -r "$1" ] && content="$(<"$1")" && [[ "$content" =~ $re ]]; then
    iso_epoch "${BASH_REMATCH[1]}" || true
  fi
}

# hold_state <file>: "none" when there is no such file, "applied <seconds since
# 1970>", and "pending" for anything else, a file that cannot be read or
# understood included.
hold_state() {
  local content when re='^applied (.*)$'
  if [ ! -e "$1" ] && [ ! -L "$1" ]; then
    echo none
    return 0
  fi
  if [ -f "$1" ] && [ -r "$1" ] && content="$(<"$1")" && [[ "$content" =~ $re ]] &&
    when="$(iso_epoch "${BASH_REMATCH[1]}")"; then
    echo "applied $when"
  else
    echo pending
  fi
}

# prune_last_backup <backup.log> <hold file> <now>: prints the time to give as
# --last-backup (the one in the name of the last "backup ok" line's dump), or,
# with status 1, why none may be given. After that line the log must say that
# the clean-up of old backups ended well, and nowhere that it FAILED: otherwise
# dumps older than BACKUP_KEEP_DAYS may still be kept. There is no falling back
# to an earlier backup. bucket_backups then asks the bucket itself.
prune_last_backup() {
  local found name cleanup when state
  if ((BACKUP_KEEP_DAYS > 14)); then
    echo "backups are kept $BACKUP_KEEP_DAYS days, more than the 14 that deleting pictures assumes"
    return 1
  fi
  if [ ! -r "$1" ]; then
    echo "there is no backup.log to read"
    return 1
  fi
  found="$(awk '$2 == "backup" && $3 == "ok:" { name = $4; ok = 0; failed = 0; next }
    /clean-up of old backups FAILED/ { failed = 1 }
    /^[^ ]+ clean-up of old backups ok$/ { ok = 1 }
    END { if (name != "") print name, (failed ? "failed" : ok ? "ok" : "unsaid") }' "$1")" || found=""
  if [ -z "$found" ]; then
    echo "backup.log has no successful backup"
    return 1
  fi
  name="${found% *}"
  cleanup="${found##* }"
  if [ "$cleanup" = failed ]; then
    echo "the clean-up of old backups FAILED after the last backup, $name"
    return 1
  fi
  if [ "$cleanup" != ok ]; then
    echo "backup.log does not say that old backups were cleaned up after the last backup, $name"
    return 1
  fi
  if ! when="$(backup_epoch "$name")"; then
    echo "the last backup's name holds no time: $name"
    return 1
  fi
  if ((when > $3)); then
    echo "the last backup is dated in the future: $name"
    return 1
  fi
  state="$(hold_state "$2")"
  case "$state" in
    none) ;;
    pending)
      echo "the database was restored and no prune-images.sh --apply has succeeded since"
      return 1
      ;;
    *)
      if ((when - ${state#applied } <= 15 * 86400)); then
        echo "the last backup, $name, is not more than 15 days after the first --apply since the restore"
        return 1
      fi
      ;;
  esac
  echo "${name:6:4}-${name:10:2}-${name:12:2}T${name:15:2}:${name:17:2}:${name:19:2}Z"
}

# judge_bucket_backups <T> <now>: reads the names in the backup bucket, one per
# line, and says whether they bear out T (what prune_last_backup printed): the
# dump of T is there, no dump is more than BACKUP_KEEP_DAYS days older than T,
# and none is dated after <now>. Prints why not, with status 1. Names that are
# not a dump's are skipped.
judge_bucket_backups() {
  local t want name when found="" old="" future=""
  if ! t="$(iso_epoch "$1")"; then
    echo "no time to compare the backups with"
    return 1
  fi
  want="buygo-${1//[-:]/}.dump"
  while IFS= read -r name || [ -n "$name" ]; do
    when="$(backup_epoch "$name")" || continue
    if [ "$name" = "$want" ]; then found=yes; fi
    if ((t - when > BACKUP_KEEP_DAYS * 86400)); then old="$name"; fi
    if ((when > $2)); then future="$name"; fi
  done
  if [ -z "$found" ]; then
    echo "the backup bucket does not hold $want"
  elif [ -n "$old" ]; then
    echo "the backup bucket still holds $old, more than $BACKUP_KEEP_DAYS days older than the last backup"
  elif [ -n "$future" ]; then
    echo "the backup bucket holds a dump dated in the future, $future"
  else
    return 0
  fi
  return 1
}

# bucket_backups <T> <now>: judge_bucket_backups on what the backup bucket
# lists now, asked as backup.sh asks. A listing that fails says nothing.
bucket_backups() {
  local listing
  # A subshell: backup_settings stops it when a setting is missing.
  if ! listing="$(backup_settings && aws_s3 ls "s3://$BUCKET/buygo-" </dev/null)"; then
    echo "the backup bucket could not be listed"
    return 1
  fi
  printf '%s\n' "$listing" | awk '{ print $NF }' | judge_bucket_backups "$1" "$2"
}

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

# judge_prune <prune.log> <hold file> <now>: the last run of prune-images.sh.
# Attention when it failed, and while a restore waits for a successful --apply.
judge_prune() {
  local line when run pending="" re='^([^ ]+) (report|apply) exit ([0-9]+): ?(.*)$'
  if [ "$(hold_state "$2")" = pending ]; then
    pending="; the database was restored: run prune-images.sh --apply"
    # prune-images.sh records nothing against a hold whose time it cannot read.
    [ -n "$(hold_since "$2")" ] || pending="; prune-hold cannot be read: write it again as the README says, then run prune-images.sh --apply"
  fi
  line="$(tail -n 1 "$1" 2>/dev/null || true)"
  if [ -z "$line" ]; then
    if [ -n "$pending" ]; then
      say_attention "pictures clean-up: never run$pending"
    else
      say_info "pictures clean-up: never run"
    fi
    return 0
  fi
  # iso_epoch runs in a subshell, so BASH_REMATCH stays the line's.
  if ! [[ "$line" =~ $re ]] || ! when="$(iso_epoch "${BASH_REMATCH[1]}")"; then
    say_attention "pictures clean-up: last line of prune.log unreadable$pending"
    return 0
  fi
  run="pictures clean-up: ${BASH_REMATCH[2]} run $(age_text $(($3 - when))) ago"
  if [ "${BASH_REMATCH[3]}" != 0 ]; then
    say_attention "$run failed (exit ${BASH_REMATCH[3]}): ${BASH_REMATCH[4]}$pending"
  elif [ -n "$pending" ]; then
    say_attention "$run, exit 0$pending"
  elif [[ "${BASH_REMATCH[4]}" =~ \[(nothing\ deleted:\ [^]]*)\] ]]; then
    # Not a fault, but trash/ only grows while this lasts.
    say_ok "$run, exit 0 (${BASH_REMATCH[1]})"
  else
    say_ok "$run, exit 0"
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

# judge_preview <origin> <http status> <home page's HTML>: the page must answer
# 200, and its og:image must be an address of the site, which the web server
# writes into index.html (site.conf). Status 000 or none: no answer to read.
judge_preview() {
  case "$2" in
    200) ;;
    "" | 000)
      say_attention "preview tags: $1/ could not be fetched"
      return
      ;;
    *)
      say_attention "preview tags: $1/ answered $2 (expected 200)"
      return
      ;;
  esac
  case "$3" in
    *"property=\"og:image\" content=\"$1/"*) say_ok "preview tags: $1/ has its og:image" ;;
    *) say_attention "preview tags: $1/ has no og:image under this address (the page's template is not applied)" ;;
  esac
}

# size_text <bytes>: "850 B", "12.3 KB", "4.5 MB", "6.1 GB" (powers of 1000, as R2 counts).
size_text() {
  local b="$1"
  if ((b >= 1000000000)); then
    echo "$((b / 1000000000)).$((b % 1000000000 / 100000000)) GB"
  elif ((b >= 1000000)); then
    echo "$((b / 1000000)).$((b % 1000000 / 100000)) MB"
  elif ((b >= 1000)); then
    echo "$((b / 1000)).$((b % 1000 / 100)) KB"
  else
    echo "$b B"
  fi
}

# judge_images <list_images' exit status> <its output> <bytes> <objects> <seconds>:
# attention at <bytes> or <objects> or more, and when the pictures could not
# be counted (the line says why, in a few words, and never names a secret).
judge_images() {
  local status="$1" listing="$2" max_bytes="$3" max_objects="$4" seconds="$5" objects size limit
  limit="ATTENTION from $(size_text "$max_bytes") or $max_objects objects"
  case "$status" in
    0) ;;
    64) say_attention "pictures stored: not counted (the image bucket's settings are not all in .env)"; return ;;
    124) say_attention "pictures stored: not counted (no answer within $seconds s)"; return ;;
    125) say_attention "pictures stored: not counted (podman could not run the aws-cli image; the first backup pulls it)"; return ;;
    *) say_attention "pictures stored: not counted (the listing failed, exit $status: key, bucket or network)"; return ;;
  esac
  objects="$(printf '%s\n' "$listing" | sed -n 's/^ *Total Objects: *\([0-9][0-9]*\) *$/\1/p' | tail -n 1)"
  size="$(printf '%s\n' "$listing" | sed -n 's/^ *Total Size: *\([0-9][0-9]*\) *$/\1/p' | tail -n 1)"
  if [ -z "$objects" ] || [ -z "$size" ]; then
    say_attention "pictures stored: not counted (the answer could not be read)"
    return
  fi
  # A number with leading zeros would be octal.
  objects=$((10#$objects))
  size=$((10#$size))
  if ((size >= max_bytes || objects >= max_objects)); then
    say_attention "pictures stored: $objects objects, $(size_text "$size") ($limit)"
  else
    say_ok "pictures stored: $objects objects, $(size_text "$size") ($limit)"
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
