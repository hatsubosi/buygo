#!/bin/bash
# Tests what ci-entry.sh accepts: the command the deployment key may send, and
# the members of the archive of scripts it installs. Needs only bash 3.2 or
# later, tar (GNU or bsdtar) and mkfifo; no host, no ssh, no podman.
#
#   bash deploy/test-ci-entry.sh
#
# Not covered: sshd's side (restrict, the forced command) and the deployment
# itself. The rehearsal covers those (README.md, 在本機演練).
set -u
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-ci-entry-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT
# shellcheck source=ci-entry.sh
. "$here/ci-entry.sh"
set +e +o pipefail
# No AppleDouble files from macOS's tar.
export COPYFILE_DISABLE=1

fails=0
checks=0

# check <description> <expected> <actual>
check() {
  checks=$((checks + 1))
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    fails=$((fails + 1))
    printf 'FAIL %s\n  expected: %s\n  actual:   %s\n' "$1" "$2" "$3"
  fi
}

TAG=89abcdef0123456789abcdef0123456789abcdef0123456789abcdef01234567
WEB=sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
API=sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef

# request <command>: what request_fields takes from it, or "refused".
request() { request_fields "$1" || echo refused; }

check "deploy <tag> <web> <api>" "$TAG $WEB $API" "$(request "deploy $TAG $WEB $API")"
check "no command (a login)" refused "$(request "")"
check "another command" refused "$(request "cat /opt/buygo/deploy/.env")"
check "a second command after ;" refused "$(request "deploy $TAG $WEB $API; id")"
check "a second command after &&" refused "$(request "deploy $TAG $WEB $API && id")"
check "a second line" refused "$(request "deploy $TAG $WEB $API"$'\n'"id")"
check "a line break after the API digest" refused "$(request "deploy $TAG $WEB $API"$'\n')"
check "a line break between the digests" refused "$(request "deploy $TAG $WEB"$'\n'"$API")"
# shellcheck disable=SC2016 # must arrive unexpanded
check "a command substitution" refused "$(request 'deploy $(id)')"
# shellcheck disable=SC2016
check "backquotes" refused "$(request 'deploy `id`')"
check "63 characters" refused "$(request "deploy ${TAG%?} $WEB $API")"
check "65 characters" refused "$(request "deploy ${TAG}0 $WEB $API")"
check "40 characters" refused "$(request "deploy ${TAG:0:40} $WEB $API")"
check "upper case" refused "$(request "deploy ${TAG/89abcdef/89ABCDEF} $WEB $API")"
check "not hex" refused "$(request "deploy ${TAG%?}g $WEB $API")"
check "a branch name" refused "$(request "deploy main $WEB $API")"
check "two spaces" refused "$(request "deploy  $TAG $WEB $API")"
check "two spaces before a digest" refused "$(request "deploy $TAG  $WEB $API")"
check "a tab" refused "$(request "deploy"$'\t'"$TAG $WEB $API")"
check "a tab before a digest" refused "$(request "deploy $TAG $WEB"$'\t'"$API")"
check "a space at the end" refused "$(request "deploy $TAG $WEB $API ")"
check "a space in front" refused "$(request " deploy $TAG $WEB $API")"
check "DEPLOY" refused "$(request "DEPLOY $TAG $WEB $API")"
check "the script's path" refused "$(request "/opt/buygo/deploy/deploy.sh $TAG $WEB $API")"
check "scp (old protocol)" refused "$(request "scp -t /opt/buygo/deploy/")"
check "sftp" refused "$(request "internal-sftp")"
check "sftp-server" refused "$(request "/usr/libexec/openssh/sftp-server")"

# The digests are required, and exactly sha256: and 64 lowercase hex digits.
check "no digests (the old request)" refused "$(request "deploy $TAG")"
check "the old request is named as such" yes "$(old_request "deploy $TAG" && echo yes)"
check "a digest request is not the old one" no "$(if old_request "deploy $TAG $WEB $API"; then echo yes; else echo no; fi)"
check "only the web digest" refused "$(request "deploy $TAG $WEB")"
check "a space after the hash and nothing else" refused "$(request "deploy $TAG ")"
check "four digests" refused "$(request "deploy $TAG $WEB $API $API")"
check "digests swapped for a tag" refused "$(request "deploy $TAG latest $API")"
check "upper case hex in the web digest" refused "$(request "deploy $TAG sha256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA $API")"
check "one upper case letter in the API digest" refused "$(request "deploy $TAG $WEB ${API%?}F")"
check "63 hex digits" refused "$(request "deploy $TAG ${WEB%?} $API")"
check "65 hex digits" refused "$(request "deploy $TAG ${WEB}a $API")"
check "no sha256: prefix" refused "$(request "deploy $TAG ${WEB#sha256:} $API")"
check "sha512:" refused "$(request "deploy $TAG sha512:${WEB#sha256:} $API")"
check "SHA256:" refused "$(request "deploy $TAG SHA256:${WEB#sha256:} $API")"
check "not hex in the API digest" refused "$(request "deploy $TAG $WEB ${API%?}g")"
check "a command after the API digest" refused "$(request "deploy $TAG $WEB $API;rm -rf /")"
check "a command after the API digest, with a space" refused "$(request "deploy $TAG $WEB $API ;rm -rf /")"
check "a command after the web digest" refused "$(request "deploy $TAG $WEB;rm -rf / $API")"
check "a command substitution as a digest" refused "$(request "deploy $TAG sha256:\$(id) $API")"
check "a space inside a digest" refused "$(request "deploy $TAG sha256:${WEB:7:30} ${WEB:37} $API")"
check "an image name instead of a digest" refused "$(request "deploy $TAG ghcr.io/x/buygo-web@$WEB $API")"

# The whole script, run as sshd runs it: a request it refuses ends with status
# 2 and a message before anything is touched (no /opt/buygo here, no podman).
# entry <command>: the exit status and the message.
entry() {
  local out status
  out="$(SSH_ORIGINAL_COMMAND="$1" bash "$here/ci-entry.sh" 2>&1 </dev/null)"
  status=$?
  echo "$status ${out#ci-entry: refused: }"
}
check "the old request is refused with a reason" \
  '2 the request has no image digests: send "deploy <hash> <web digest> <api digest>" (the Deploy workflow does); a version is never pulled by its tag alone here' \
  "$(entry "deploy $TAG")"
check "a malformed digest is refused before anything runs" \
  "2 not \"deploy <full commit hash> <sha256:web digest> <sha256:api digest>\": deploy\\ $TAG\\ $WEB\\ ${API%?}F" \
  "$(entry "deploy $TAG $WEB ${API%?}F")"

# A good set of files, as proxy.Dockerfile puts them in the image.
good="$work/good"
mkdir -p "$good/deploy/quadlet"
for f in "${FILES[@]}"; do echo "# $f" >"$good/deploy/$f"; done
for f in buygo.pod buygo-db.container buygo-api.container buygo-web.container buygo-storage.container; do
  echo "[Unit]" >"$good/deploy/quadlet/$f"
done
echo "APP_ENV=production" >"$work/.env"

# new_archive: the path of a new, empty file for an archive.
new_archive() { mktemp "$work/archive.XXXXXX"; }

# archive <tar arguments>...: makes an archive from the good files and the
# given extras (relative to $good, -P keeps ../ and absolute names), prints
# its path.
archive() {
  local file
  file="$(new_archive)"
  tar -cPf "$file" -C "$good" "$@" 2>/dev/null
  echo "$file"
}

# verdict <file.tar>: "ok" or check_archive's reason.
verdict() { check_archive "$1" && echo ok; }

check "the expected files" ok "$(verdict "$(archive deploy)")"

echo x >"$work/evil"
echo x >"$good/evil"
check "../x" "unexpected member: - ../evil" "$(verdict "$(archive deploy ../evil)")"
check "an absolute path" "unexpected member: - $work/evil" "$(verdict "$(archive deploy "$work/evil")")"
check "deploy/../x" "unexpected member: - deploy/../evil" "$(verdict "$(archive deploy deploy/../evil)")"

# Each variant gets its own copy of the good files.
# variant <name> <command run in the copy's deploy/>: prints its archive.
variant() {
  rm -rf "$work/v"
  mkdir -p "$work/v"
  cp -R "$good/deploy" "$work/v/deploy"
  (cd "$work/v/deploy" && eval "$2") >/dev/null 2>&1
  local file
  file="$(new_archive)"
  tar -cf "$file" -C "$work/v" deploy 2>/dev/null
  echo "$file"
}

check "a symlink" "unexpected member: l deploy/extra" "$(verdict "$(variant symlink 'ln -s /etc/passwd extra')")"
check "lib.sh as a symlink to .env" "unexpected member: l deploy/lib.sh" \
  "$(verdict "$(variant lib-link 'rm lib.sh && ln -s .env lib.sh')")"
check "quadlet as a symlink" "unexpected member: l deploy/quadlet" \
  "$(verdict "$(variant quadlet-link 'rm -r quadlet && ln -s /home/deploy/.config/containers/systemd quadlet')")"
# Which of the two names tar stores as the link depends on the order it reads.
result="$(verdict "$(variant hardlink 'rm restore.sh && ln backup.sh restore.sh')")"
check "a hard link" "unexpected member: h deploy/" "${result%%deploy/*}deploy/"
check "a FIFO" "unexpected member: p deploy/extra" "$(verdict "$(variant fifo 'mkfifo extra')")"
check ".env" "unexpected member: - deploy/.env" "$(verdict "$(variant env 'echo DB_PASSWORD=x >.env')")"
check "authorized_keys" "unexpected member: - deploy/authorized_keys" \
  "$(verdict "$(variant keys 'echo x >authorized_keys')")"
check "a unit with another name" "unexpected member: - deploy/quadlet/evil.sh" \
  "$(verdict "$(variant unit 'echo x >quadlet/evil.sh')")"
check "a folder in quadlet" "unexpected member: d deploy/quadlet/sub/" \
  "$(verdict "$(variant subdir 'mkdir quadlet/sub')")"
check "a hidden unit" "unexpected member: - deploy/quadlet/.x.container" \
  "$(verdict "$(variant hidden 'echo x >quadlet/.x.container')")"
check "a name with a line break" "unexpected member: - deploy/a\\\\nb" \
  "$(verdict "$(variant newline 'echo x >"a
b"')")"
check "a missing script" "missing: deploy/restore.sh" "$(verdict "$(variant missing 'rm restore.sh')")"
check "a missing status.sh" "missing: deploy/status.sh" "$(verdict "$(variant nostatus 'rm status.sh')")"
check "a missing check-settings.sh" "missing: deploy/check-settings.sh" "$(verdict "$(variant nocheck 'rm check-settings.sh')")"
check "no pod" "missing: deploy/quadlet/buygo.pod" "$(verdict "$(variant nopod 'rm quadlet/buygo.pod')")"
# proxy.Dockerfile puts into the image exactly the files FILES expects: one
# missing there would make every deployment fail at "missing: deploy/<file>".
copied="$(sed -n 's#^COPY --from=deploy \(.*\) /buygo/deploy/$#\1#p' "$here/proxy.Dockerfile" | tr ' ' '\n' | sort | tr '\n' ' ')"
expected="$(printf '%s\n' "${FILES[@]}" | sort | tr '\n' ' ')"
check "proxy.Dockerfile copies the files FILES lists" "$expected" "$copied"
mkdir -p "$work/o/other"
file="$(new_archive)"
tar -cf "$file" -C "$work/o" other
check "another top folder" "unexpected member: d other/" "$(verdict "$file")"

# The same member twice: the second would win when unpacked.
file="$(new_archive)"
tar -cf "$file" -C "$good" deploy 2>/dev/null
tar -rf "$file" -C "$good" deploy/lib.sh 2>/dev/null
check "a member twice" "a member twice: deploy/lib.sh" "$(verdict "$file")"

head -c $((LIMIT + 1)) /dev/zero >"$work/big"
check "too large" "larger than $LIMIT bytes" "$(verdict "$work/big")"
echo "not an archive" >"$work/junk"
check "not a tar archive" "not a tar archive" "$(verdict "$work/junk")"
: >"$work/empty"
check "an empty file" "empty" "$(verdict "$work/empty")"
file="$(new_archive)"
tar -cf "$file" -T /dev/null
check "an archive with no members" "no members" "$(verdict "$file")"

# After unpacking, the tree is checked again.
mkdir -p "$work/tree/deploy"
echo x >"$work/tree/deploy/lib.sh"
check "a tree of files" "" "$(check_tree "$work/tree")"
ln -s ../.env "$work/tree/deploy/link"
check "a tree with a symlink" "not a regular file or folder: $work/tree/deploy/link" "$(check_tree "$work/tree")"

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
