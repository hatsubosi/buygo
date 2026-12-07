#!/bin/bash
# Point this clone's git hooks at scripts/git-hooks/ (run once per clone).
# Uses the git that runs this script; on a machine with a broken git first in
# PATH, run it as GIT=/usr/bin/git scripts/install-git-hooks.sh.
set -eu
GIT=${GIT:-git}
ROOT=$("$GIT" rev-parse --show-toplevel)
"$GIT" -C "$ROOT" config core.hooksPath scripts/git-hooks
echo "git hooks: core.hooksPath = $("$GIT" -C "$ROOT" config core.hooksPath)"
