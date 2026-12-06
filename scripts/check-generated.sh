#!/bin/bash
# Regenerates everything derived from proto/ and fails if the result differs
# from what is in the git index (committed or staged). Needs buf, Go, and
# `npm ci` already run in web/ (the TypeScript plugins come from node_modules).
# Set GIT to override the git binary, e.g. GIT=/usr/bin/git.
set -euo pipefail
cd "$(dirname "$0")/.."
GIT="${GIT:-git}"

GENERATED=(
  api/gen
  api/docs/api.md
  api/internal/adapter/interceptor/auth_policy_generated.go
  web/src/app/core/api/gen
)

buf lint
buf generate
buf generate --template buf.gen.doc.yaml
(cd api && go generate ./internal/adapter/interceptor/)

changed="$("$GIT" diff --name-only -- "${GENERATED[@]}")"
untracked="$("$GIT" ls-files --others --exclude-standard -- "${GENERATED[@]}")"
if [ -n "$changed$untracked" ]; then
  echo "Generated code does not match proto/. Commit the regenerated files:" >&2
  printf '%s\n' $changed $untracked >&2
  exit 1
fi
echo "Generated code matches proto/."
