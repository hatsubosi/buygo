#!/bin/bash
# The only thing the deployment key in GitHub can run on the host. Its line in
# ~deploy/.ssh/authorized_keys is
#
#   restrict,command="/opt/buygo/deploy/ci-entry.sh" ssh-ed25519 AAAA...
#
# so sshd runs this script whatever the client asked for, with no terminal and
# no forwarding. It accepts one request,
#
#   deploy <full commit hash> <digest of buygo-web> <digest of buygo-api>
#
# (each digest sha256: and 64 lowercase hex digits, the ones the Images
# workflow printed when it pushed), with nothing on standard input, and refuses
# everything else (exit status 2), a request without the digests included: a
# tag can be moved in the registry, a digest names one image.
#
# The scripts and the units are not uploaded: they come out of that version's
# buygo-web image, which proxy.Dockerfile builds from the same commit with
# them in /buygo/deploy, and which is pulled by its digest. This script checks
# every member, puts them here and runs deploy.sh <hash> <digests>; its output
# and exit status go back to the client.
# Nothing the client sends reaches a file, a shell or an expansion.
#
# The administrator installs this file, owned by root (launch-checklist.md).
# A deployment never replaces it, and says so when the version's copy differs.
set -euo pipefail

DIR=/opt/buygo/deploy
# The archive of the files is about 90 KB.
LIMIT=$((1024 * 1024))
# What a deployment installs, besides quadlet/. ci-entry.sh comes along only
# to be compared with this one.
FILES=(cloudflare-ips.txt lib.sh deploy.sh check-settings.sh backup.sh restore.sh restore-images.sh prune-images.sh status.sh ci-entry.sh)

# request_fields <command>: "<hash> <web digest> <api digest>" from exactly
# `deploy <40 lowercase hex> sha256:<64 lowercase hex> sha256:<64 lowercase hex>`,
# one space between the words, nothing before or after. Fails on anything else.
request_fields() {
  local re='^deploy ([0-9a-f]{40}) (sha256:[0-9a-f]{64}) (sha256:[0-9a-f]{64})$'
  [[ "$1" =~ $re ]] || return 1
  printf '%s %s %s\n' "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}"
}

# old_request <command>: whether it is `deploy <hash>`, as the workflow sent it
# before it sent digests. Only to say what is wrong.
old_request() {
  local re='^deploy [0-9a-f]{40}$'
  [[ "$1" =~ $re ]]
}

# allowed_member <name> <type>: whether an archive member may be installed.
# <type> is the first letter of `tar -tv`: - a regular file, d a directory.
allowed_member() {
  local file
  case "$2:$1" in
    d:deploy/ | d:deploy/quadlet/) return 0 ;;
    -:deploy/quadlet/*) [[ "${1#deploy/quadlet/}" =~ ^[a-z0-9][a-z0-9-]*\.(container|pod)$ ]] ;;
    -:deploy/*)
      for file in "${FILES[@]}"; do
        [ "$1" != "deploy/$file" ] || return 0
      done
      return 1
      ;;
    *) return 1 ;;
  esac
}

# check_archive <file.tar>: whether it holds only the expected files and
# folders, each once, under deploy/, and all of FILES. Prints the first
# problem. Nothing is unpacked here.
check_archive() {
  local size listing types name file i
  local names=() kinds=()
  size="$(wc -c <"$1" | tr -d ' ')"
  if ((size > LIMIT)); then
    echo "larger than $LIMIT bytes"
    return 1
  elif ((size == 0)); then
    echo "empty"
    return 1
  fi
  # Both listings print a name that holds a line break as \n (GNU tar and
  # bsdtar alike), so each member is one line.
  listing="$(tar -tf "$1" 2>/dev/null)" || {
    echo "not a tar archive"
    return 1
  }
  types="$(tar -tvf "$1" 2>/dev/null | cut -c1)" || {
    echo "not a tar archive"
    return 1
  }
  if [ -z "$listing" ]; then
    echo "no members"
    return 1
  fi
  while IFS= read -r name; do names+=("$name"); done <<<"$listing"
  while IFS= read -r name; do kinds+=("$name"); done <<<"$types"
  if [ "${#names[@]}" != "${#kinds[@]}" ]; then
    echo "the two listings disagree"
    return 1
  fi
  for i in "${!names[@]}"; do
    if ! allowed_member "${names[$i]}" "${kinds[$i]}"; then
      echo "unexpected member: ${kinds[$i]} $(printf %q "${names[$i]}")"
      return 1
    fi
  done
  name="$(printf '%s\n' "${names[@]}" | sort | uniq -d | head -n 1)"
  if [ -n "$name" ]; then
    echo "a member twice: $(printf %q "$name")"
    return 1
  fi
  for file in "${FILES[@]}" quadlet/buygo.pod; do
    if ! grep -qxF "deploy/$file" <<<"$listing"; then
      echo "missing: deploy/$file"
      return 1
    fi
  done
}

# check_tree <folder>: after unpacking, again: only regular files and folders.
check_tree() {
  local odd
  odd="$(find "$1" ! -type f ! -type d)"
  if [ -n "$odd" ]; then
    echo "not a regular file or folder: $(printf %q "${odd%%$'\n'*}")"
    return 1
  fi
}

refuse() {
  echo "ci-entry: refused: $1" >&2
  logger -t buygo-ci-entry "refused: $1" 2>/dev/null || true
  exit 2
}

# failed <what>: as deploy.sh records a failure, with nothing changed.
failed() {
  local previous
  echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $tag failed: $1 (nothing was changed)" | tee -a deployed.log >&2
  previous="$(awk -v tag="$tag" '$3 == "ok" && $2 != tag { last = $2 } END { print last }' deployed.log)"
  if [ -n "$previous" ]; then
    echo "The previous version is $previous." >&2
  fi
  exit 1
}

main() {
  local request="${SSH_ORIGINAL_COMMAND:-}" registry image ctr="" work status problem fields web_digest api_digest
  if ! fields="$(request_fields "$request")"; then
    if old_request "$request"; then
      refuse "the request has no image digests: send \"deploy <hash> <web digest> <api digest>\" (the Deploy workflow does); a version is never pulled by its tag alone here"
    fi
    refuse "$(printf 'not "deploy <full commit hash> <sha256:web digest> <sha256:api digest>": %q' "${request:0:200}")"
  fi
  read -r tag web_digest api_digest <<<"$fields"
  # Anything sent along is a mistake (an old client uploading files): it is
  # never used, so say so instead of deploying without it.
  if IFS= read -r -n 1 -t 10 _; then
    refuse "standard input must be empty (ssh -n)"
  elif (($? > 128)); then
    refuse "standard input was not closed (ssh -n)"
  fi

  cd "$DIR"
  export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
  # One deployment at a time. Only this shell holds the lock: every command
  # below gets 9>&-, so no process left behind (podman's) keeps it.
  exec 9>>.ci-entry.lock
  flock -n 9 || refuse "another deployment is running"
  [ -r .env ] || refuse "there is no $DIR/.env"

  registry="$(sed -n 's/^BUYGO_IMAGE_REGISTRY=//p' .env | tail -n 1)"
  # By digest: the scripts below run on this host, so they must come out of
  # the image CI built, not whatever the tag points to by now. deploy.sh pulls
  # the tags and compares them with the digests too.
  image="${registry:-ghcr.io/hatsubosi}/buygo-web@$web_digest"
  podman pull --quiet "$image" >/dev/null 9>&- || failed "pulling $image"

  work="$(mktemp -d "$DIR/.ci-entry.XXXXXX")"
  # shellcheck disable=SC2064 # $work and $ctr as they are now
  trap "rm -rf '$work'" EXIT
  ctr="$(podman create "$image" 9>&-)" || failed "reading the files in $image"
  # shellcheck disable=SC2064
  trap "rm -rf '$work'; podman rm -f $ctr >/dev/null 2>&1 9>&- || true" EXIT
  set +o pipefail
  podman cp "$ctr:/buygo/deploy" - 9>&- | head -c $((LIMIT + 1)) >"$work/files.tar"
  status="${PIPESTATUS[0]}"
  set -o pipefail
  if [ "$(wc -c <"$work/files.tar" | tr -d ' ')" -le "$LIMIT" ] && [ "$status" != 0 ]; then
    failed "reading the files in $image; an image older than ci-entry.sh has none"
  fi
  problem="$(check_archive "$work/files.tar")" || failed "the files in $image: $problem"
  mkdir "$work/x"
  tar -xf "$work/files.tar" -C "$work/x" --no-same-owner || failed "unpacking the files in $image"
  problem="$(check_tree "$work/x")" || failed "the files in $image: $problem"

  local file from="$work/x/deploy"
  if [ "$(<"$from/ci-entry.sh")" != "$(<"${BASH_SOURCE[0]}")" ]; then
    echo "NOTE: this version's ci-entry.sh differs from $DIR/ci-entry.sh; the administrator installs it (deploy/README.md)." >&2
  fi
  chmod -R u=rwX,go=rX "$from"
  chmod 755 "$from"/*.sh
  for file in "${FILES[@]}"; do
    [ "$file" = ci-entry.sh ] || mv -fT "$from/$file" "$file"
  done
  if [ -e quadlet ] || [ -L quadlet ]; then mv quadlet "$work/old-quadlet"; fi
  mv -T "$from/quadlet" quadlet

  status=0
  ./deploy.sh "$tag" "$web_digest" "$api_digest" </dev/null 9>&- || status=$?
  exit "$status"
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main
fi
