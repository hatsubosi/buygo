#!/bin/bash
# Deploys one version on this host:
#
#   deploy/deploy.sh <full commit hash>
#
# Pulls the two images with that tag, migrates the database, replaces the API
# and the web server, and checks the site. Going back is the same command with
# the previous tag: migrations only ever add, so older code keeps working.
# If the migration fails nothing is restarted. Every run is written to
# deployed.log.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh

TAG="${1:-}"
if ! [[ "$TAG" =~ ^[0-9a-f]{40}$ ]]; then
  echo "usage: deploy/deploy.sh <full commit hash, 40 characters>" >&2
  exit 2
fi
export BUYGO_TAG="$TAG"
LOG=deployed.log
touch "$LOG"
# The last version that passed the check, other than this one.
previous="$(awk -v tag="$TAG" '$3 == "ok" && $2 != tag { last = $2 } END { print last }' "$LOG")"

# failed <what>: records the failure and names the version to go back to.
failed() {
  log "$TAG failed: $1" | tee -a "$LOG" >&2
  if [ -n "$previous" ]; then
    echo "The previous version is $previous. To go back: deploy/deploy.sh $previous" >&2
  else
    echo "There is no previous version." >&2
  fi
  exit 1
}

compose pull --quiet api web migrate || failed "pulling the images (nothing was changed)"
compose up -d --wait --wait-timeout 120 db || failed "starting the database"
compose run --rm -T migrate || failed "migrating (nothing was restarted)"

if ! compose up -d --wait --wait-timeout 120 api web; then
  compose logs --no-color --no-log-prefix --tail 20 api web >&2 || true
  failed "starting the API and the web server"
fi

# Through the web server, with the real host name and certificate, but on this
# machine. The first certificate can take a minute.
origin="$(compose exec -T web printenv BUYGO_SITE_ORIGIN)" || failed "reading the site address"
check() { curl -fsS --max-time 10 --connect-to "::127.0.0.1:" "$origin$1"; }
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
  *) failed "checking $origin" ;;
esac

log "$TAG ok" | tee -a "$LOG"
