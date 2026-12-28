#!/bin/bash
# Checks the settings in .env the way deploy.sh will, and changes nothing:
#
#   deploy/check-settings.sh [<full commit hash>]
#
# Run it after editing .env, before choosing a time to deploy. It looks at the
# lines of .env, writes the API's settings to a temporary file, has the API
# image run `admin check-config` with them, and removes the file. The image is
# the one of the version now running (the last "ok" in deployed.log) unless a
# hash is given; if that image is not on this host yet, podman fetches it. It
# prints "settings ok" and what is on, or every problem; the exit status is 0,
# 1, or 2 when it could not check (no version to check with, a wrong argument,
# the check did not run). It cannot tell a well-formed but wrong secret, a
# bucket that does not exist or a database password that does not match from a
# right one: those show only when the site uses them.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh

tag="${1:-}"
if [ -z "$tag" ]; then
  tag="$(awk '$3 == "ok" { last = $2 } END { print last }' deployed.log 2>/dev/null || true)"
  if [ -z "$tag" ]; then
    echo "No version has been deployed on this host yet: give the full commit hash to check with." >&2
    exit 2
  fi
fi
if ! [[ "$tag" =~ ^[0-9a-f]{64}$ ]]; then
  echo "usage: deploy/check-settings.sh [<full commit hash, 64 characters>]" >&2
  exit 2
fi

require_settings
if ! problems="$(check_env_lines .env)"; then
  printf '%s\n' "$problems" >&2
  echo "The lines of .env are refused." >&2
  exit 1
fi
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-check-settings.XXXXXX")"
trap 'rm -rf "$work"' EXIT
write_env "$work"
checked=0
run_check "$work/api.env" "$(registry)/buygo-api:$tag" || checked=$?
case "$checked" in
  0) ;;
  1)
    echo "The settings in .env are refused; nothing was changed." >&2
    exit 1
    ;;
  *)
    echo "The check could not run; nothing was changed." >&2
    exit 2
    ;;
esac
