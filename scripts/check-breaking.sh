#!/bin/bash
# Fails if proto/ changed in a way that breaks clients already in use, compared
# with a base commit (default: main). The rules are in buf.yaml.
#
#   scripts/check-breaking.sh [base]
#
# The promise starts with the commit that added this script: a base without it
# is from before launch and is not compared. Set GIT to override the git binary.
set -euo pipefail
cd "$(dirname "$0")/.."
GIT="${GIT:-git}"
BASE="${1:-main}"

# GitHub sends an id of all zeros as the base when a branch is pushed for the first time.
if [[ "$BASE" =~ ^0+$ ]]; then
  echo "No base commit: nothing to compare with."
  exit 0
fi
if ! "$GIT" rev-parse --quiet --verify "$BASE^{commit}" >/dev/null; then
  echo "Unknown base commit: $BASE" >&2
  exit 1
fi
if ! "$GIT" cat-file -e "$BASE:scripts/check-breaking.sh" 2>/dev/null; then
  echo "$BASE is from before the compatibility promise: not compared."
  exit 0
fi

old="$(mktemp -d)"
trap 'rm -rf "$old"' EXIT
"$GIT" archive "$BASE" buf.yaml proto | tar -x -C "$old"
if ! buf breaking --against "$old"; then
  echo "proto/ breaks clients already in use. See .agents/skills/proto-change/SKILL.md." >&2
  exit 1
fi
echo "proto/ is compatible with $BASE."
