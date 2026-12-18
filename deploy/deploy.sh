#!/bin/bash
# Deploys one version on this host:
#
#   deploy/deploy.sh <full commit hash>
#
# Pulls the images with that tag, writes the containers' new settings aside and
# has the new API image check them (admin check-config: a wrong setting stops
# the run here, with nothing changed and the site still on the version it was),
# migrates the database, installs the units in quadlet/ and restarts the API
# and the web server, and checks the site. Going back is the same command with
# the previous tag (README.md, 日常部署與退回上一版, says how far back that
# reaches; the database is not rolled back). If the check or the migration
# fails nothing is restarted. Every run is written
# to deployed.log. Run it again after changing .env; check-settings.sh checks
# a change to .env first, and changes nothing.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh

TAG="${1:-}"
if ! [[ "$TAG" =~ ^[0-9a-f]{40}$ ]]; then
  echo "usage: deploy/deploy.sh <full commit hash, 40 characters>" >&2
  exit 2
fi
require_settings
REGISTRY="$(registry)"
UNITS="${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd"
stage=env/next
LOG=deployed.log
touch "$LOG"
# The last version that passed the check, other than this one.
previous="$(awk -v tag="$TAG" '$3 == "ok" && $2 != tag { last = $2 } END { print last }' "$LOG")"

# failed <what>: records the failure and names the version to go back to.
failed() {
  log "$TAG failed: $1" | tee -a "$LOG" >&2
  if [ -n "$previous" ]; then
    echo "The previous version is $previous. To go back: $PWD/deploy.sh $previous" >&2
  else
    echo "There is no previous version." >&2
  fi
  exit 1
}

# refused <what>: a failed run that changed nothing, because the settings are
# wrong. Not a reason to go back: the site is still on the version it was.
refused() {
  local running
  rm -rf "$stage"
  log "$TAG failed: $1 (nothing was changed)" | tee -a "$LOG" >&2
  running="$(awk '$3 == "ok" { last = $2 } END { print last }' "$LOG")"
  if [ -n "$running" ]; then
    echo "Nothing was changed. The site is still running $running. Fix .env and run this again." >&2
  else
    echo "Nothing was changed. Fix .env and run this again." >&2
  fi
  exit 1
}

# prepare_bucket: creates the image bucket when it is missing and lets anyone
# read an image whose address they know; only Caddy can reach it. The same as
# storage-init in docker-compose.yml.
prepare_bucket() (
  AWS_ACCESS_KEY_ID="$(setting BUYGO_S3_ACCESS_KEY_ID)"
  AWS_SECRET_ACCESS_KEY="$(setting BUYGO_S3_SECRET_ACCESS_KEY)"
  BUCKET="$(setting BUYGO_S3_BUCKET)"
  export AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY BUCKET
  # shellcheck disable=SC2016 # for the shell in the container
  podman run --rm --pod buygo -e BUCKET -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY \
    -e AWS_DEFAULT_REGION=us-east-1 -e AWS_ENDPOINT_URL=http://storage:8333 \
    --entrypoint /bin/sh "$aws_image" -ec '
      aws s3api head-bucket --bucket "$BUCKET" >/dev/null 2>&1 || aws s3api create-bucket --bucket "$BUCKET" >/dev/null
      aws s3api put-bucket-policy --bucket "$BUCKET" --policy "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Principal\":\"*\",\"Action\":\"s3:GetObject\",\"Resource\":\"arn:aws:s3:::$BUCKET/*\"}]}"'
)

# install_unit <file>: fills in the images and puts the unit where systemd's
# generator reads it.
install_unit() {
  mkdir -p "$UNITS"
  sed -e "s|@REGISTRY@|$REGISTRY|g" -e "s|@TAG@|$TAG|g" "quadlet/$1" >"$UNITS/$1.new"
  mv "$UNITS/$1.new" "$UNITS/$1"
}

# show_logs: the last lines of the containers since this run restarted them,
# from the journal: the container of a failed start is already gone. A web
# server that will not start names the reason here (a broken file in
# /opt/buygo/sites, for instance).
show_logs() {
  local name
  for name in buygo-api buygo-web buygo-storage; do
    journalctl --user CONTAINER_NAME="$name" --since "$started" -n 15 --no-pager -o cat >&2 || true
  done
}

# same <file> <file>: whether both are there and equal (the host may lack cmp).
same() { [ -e "$1" ] && [ -e "$2" ] && [ "$(<"$1")" = "$(<"$2")" ]; }

# same_unit <file>: whether the installed unit is already this one.
same_unit() { same "quadlet/$1" "$UNITS/$1"; }

# The lines of .env first: a line no container reads would be dropped without a word.
if ! problems="$(check_env_lines .env)"; then
  printf '%s\n' "$problems" >&2
  refused "the lines in .env were refused"
fi

db_image="$(sed -n 's/^Image=//p' quadlet/buygo-db.container)"
images=("$db_image" "$REGISTRY/buygo-api:$TAG" "$REGISTRY/buygo-web:$TAG")
aws_image=docker.io/amazon/aws-cli:2.44.2
if own_storage; then
  images+=("$(sed -n 's/^Image=//p' quadlet/buygo-storage.container)" "$aws_image")
fi
# What each pull brought, one line in deployed.log: <image>@<digest>. The tag
# can be moved in the registry; the digest says which image this really was.
# A record only: nothing compares it with anything. Not an "ok" or "failed"
# line, so what reads those lines (restore.sh, ci-entry.sh, status.sh) skips it.
pulled=""
for image in "${images[@]}"; do
  podman pull --quiet "$image" >/dev/null || failed "pulling $image (nothing was changed)"
  digest="$(podman image inspect --format '{{.Digest}}' "$image" 2>/dev/null)" || digest=""
  pulled="$pulled $image@${digest:-unknown}"
done
log "$TAG pulled$pulled" | tee -a "$LOG"

# The new settings, aside. The running ones are replaced only after the check
# below and the migration, so a refused or failed run leaves them as they were.
rm -rf "$stage"
write_env "$stage" || failed "writing the containers' settings"
checked=0
run_check "$stage/api.env" "$REGISTRY/buygo-api:$TAG" || checked=$?
case "$checked" in
  0) ;;
  1) refused "the settings in .env were refused by the API of $TAG" ;;
  *) failed "running the check of the settings (nothing was changed)" ;;
esac
# Other sites on this host (README.md, 同一個 Caddy 上的其他網站): the
# folder must be there for buygo-web to start. Made once, never changed here.
# The file in it keeps Caddy from warning about an import that finds nothing.
if [ ! -d /opt/buygo/sites ]; then
  { mkdir -p /opt/buygo/sites &&
    echo "# Other sites served by BuyGo's Caddy, in *.caddy files: deploy/README.md." >/opt/buygo/sites/README.caddy; } ||
    failed "making /opt/buygo/sites"
fi
if [ ! -e "$UNITS/buygo.pod" ]; then
  install_unit buygo.pod
  install_unit buygo-db.container
  systemctl --user daemon-reload
fi
mv "$stage/db.env" env/db.env
systemctl --user start buygo-db || failed "starting the database"
podman run --rm --pod buygo --env-file "$stage/api.env" "$REGISTRY/buygo-api:$TAG" migrate up ||
  failed "migrating (nothing was restarted)"

mv "$stage/api.env" env/api.env
mv "$stage/web.env" env/web.env
# A change to the pod or the database needs those replaced as well.
restart="buygo-api buygo-web"
same_unit buygo-db.container || restart="buygo-db $restart"
same_unit buygo.pod || restart="buygo-pod $restart"
for unit in buygo.pod buygo-db.container buygo-api.container buygo-web.container; do
  install_unit "$unit"
done
if own_storage; then
  # It takes a while to stop, so only when something changed.
  if ! same "$stage/storage.env" env/storage.env || ! same_unit buygo-storage.container; then
    restart="$restart buygo-storage"
  fi
  mv "$stage/storage.env" env/storage.env
  install_unit buygo-storage.container
elif [ -e "$UNITS/buygo-storage.container" ]; then
  # Back to R2. The images here stay in the volume buygo-storage-data.
  systemctl --user stop buygo-storage || true
  rm -f "$UNITS/buygo-storage.container" env/storage.env
fi
rm -rf "$stage"
systemctl --user daemon-reload
started="$(date +'%F %T')"
# shellcheck disable=SC2086 # a list of unit names
if ! systemctl --user restart $restart; then
  show_logs
  failed "starting the API and the web server"
fi
if own_storage; then
  { systemctl --user start buygo-storage && prepare_bucket; } ||
    failed "preparing the image bucket"
  # A full disk is no reason to go back a version, so only a warning.
  writable=""
  for _ in $(seq 1 45); do
    if podman exec buygo-storage curl -sf -o /dev/null http://127.0.0.1:9333/dir/assign; then
      writable=yes
      break
    fi
    sleep 1
  done
  [ -n "$writable" ] || echo "WARNING: the image storage takes no new images. Is the disk nearly full?" >&2
fi

# Through the web server, with the real host name and certificate, but on this
# machine: firewalld's forwarding does not apply to connections from here. The
# first certificate can take a minute.
origin="$(setting BUYGO_SITE_ORIGIN)"
check() { curl -fsS --max-time 10 --connect-to "::127.0.0.1:8443" "$origin$1"; }
answer=""
for _ in $(seq 1 45); do
  if answer="$(check /auth/providers 2>&1)" && check / >/dev/null 2>&1; then
    break
  fi
  answer="no answer: $answer"
  sleep 2
done
echo "$origin/auth/providers: $answer"
case "$answer" in
  *'"dev_login":false'*) ;;
  *)
    show_logs
    failed "checking $origin"
    ;;
esac

log "$TAG ok" | tee -a "$LOG"
