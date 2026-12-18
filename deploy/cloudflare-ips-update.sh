#!/bin/bash
# Keeps the host's list of Cloudflare's addresses current. Run as root once a
# week by buygo-cloudflare-ips.timer (systemd/), or by hand:
#
#   sudo systemctl start buygo-cloudflare-ips.service
#
# It fetches Cloudflare's text lists and the same data from its API over HTTPS,
# has cloudflare-ips-check.py check them, and when the list differs from
# /etc/buygo/cloudflare-ips.txt, applies it to both places that use it: the
# firewall (firewall.sh cloudflare) and Caddy (CLOUDFLARE_IPS of buygo-web,
# restarted). Every run, it also brings either place back in line with the
# list when it differs, which is how a run that failed half-way is repaired.
#
# Each run logs one line (journalctl -t buygo-cloudflare-ips, and
# /opt/buygo/deploy/cloudflare-ips.log): unchanged, changed, skipped (the
# firewall is not in cloudflare mode), refused or failed.
#
# The administrator installs it with firewall.sh and cloudflare-ips-check.py
# in /usr/local/lib/buygo, owned by root (launch-checklist.md). Root never runs
# or reads anything the deploy user can change; Caddy's part runs as deploy.
set -uo pipefail
umask 022
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C

LIB=/usr/local/lib/buygo
LIST=/etc/buygo/cloudflare-ips.txt
TAG=buygo-cloudflare-ips
DEPLOY_DIR=/opt/buygo/deploy
V4_URL=https://www.cloudflare.com/ips-v4
V6_URL=https://www.cloudflare.com/ips-v6
API_URL=https://api.cloudflare.com/client/v4/ips
CACERT=""
# Only for the rehearsal (README.md, 在本機演練): a stand-in for Cloudflare
# and the certificate authority to check it with. Root's file; never on a
# real host.
SOURCE_OVERRIDE=/etc/buygo/cloudflare-ips-source
SOURCE_NOTE=""
# Each answer is under 1 KB today.
MAX_BYTES=65536

# report <line> [exit status]: the run's one line, then the end.
report() {
  logger -t "$TAG" -- "$1$SOURCE_NOTE" 2>/dev/null || true
  [ ! -t 1 ] || echo "$1$SOURCE_NOTE"
  # Next to backup.log, written as deploy: root writes nothing in a folder
  # deploy owns. The journal is the record deploy cannot touch.
  if [ -d "$DEPLOY_DIR" ]; then
    printf '%s %s%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$1" "$SOURCE_NOTE" |
      as_deploy sh -c 'cat >>/opt/buygo/deploy/cloudflare-ips.log' 2>/dev/null || true
  fi
  exit "${2:-0}"
}

DEPLOY_UID="$(id -u deploy 2>/dev/null)"
# as_deploy <command>...: as the deploy user, with what its Podman and its
# systemd need, and nothing else of root's environment.
as_deploy() {
  runuser -u deploy -- env -i PATH=/usr/bin:/bin HOME="/home/deploy" \
    XDG_RUNTIME_DIR="/run/user/$DEPLOY_UID" "$@"
}

[ "$(id -u)" = 0 ] || {
  echo "Run it as root." >&2
  exit 1
}

# Nothing root runs or reads may be writable by anyone else.
loose="$(find "$LIB" /etc/buygo -maxdepth 1 \( ! -user root -o -perm /022 \) -print 2>&1)"
[ -z "$loose" ] || report "failed: not root's alone: ${loose//$'\n'/, }" 1

exec 8>/run/buygo-cloudflare-ips.lock
flock -n 8 || report "failed: another run is in progress" 1

if [ -e "$SOURCE_OVERRIDE" ]; then
  # Read, never sourced; the addresses stay HTTPS, the certificates checked.
  over() { sed -n "s/^$1=//p" "$SOURCE_OVERRIDE" | tail -n 1; }
  V4_URL="$(over V4)" V6_URL="$(over V6)" API_URL="$(over API)" CACERT="$(over CACERT)"
  SOURCE_NOTE=" (source: $SOURCE_OVERRIDE)"
fi
for url in "$V4_URL" "$V6_URL" "$API_URL"; do
  [[ "$url" == https://* ]] || report "failed: not an https address: $url" 1
done

# The firewall says which way the site is reached: firewall.sh cloudflare makes
# these sets, direct removes them. In direct mode there is nothing to keep.
sets="$(firewall-cmd --permanent --get-ipsets 2>&1)" ||
  report "failed: firewalld does not answer: $sets" 1
case " $sets " in
  *" cloudflare-ipv4 "*) ;;
  *) report "skipped: the firewall is not in cloudflare mode (firewall.sh direct, or not run); nothing done" ;;
esac
[ -r "$LIST" ] || report "failed: there is no $LIST (launch-checklist.md, section 4)" 1

work="$(mktemp -d /run/buygo-cloudflare-ips.XXXXXX)" || report "failed: no temporary folder" 1
trap 'rm -rf "$work"' EXIT

# fetch <url> <file>: one answer, or the reason it is not usable. HTTPS with
# TLS 1.2 or newer and the certificate checked, no redirect followed, at most
# MAX_BYTES and 30 seconds, and only a 200.
fetch() {
  local code size
  code="$(curl -q --silent --show-error --proto =https --tlsv1.2 --max-redirs 0 \
    --connect-timeout 10 --max-time 30 --max-filesize "$MAX_BYTES" \
    ${CACERT:+--cacert "$CACERT"} -o "$2" -w '%{http_code}' "$1" 2>&1)" || {
    # curl's first line says why; the rest is advice.
    echo "fetching $1: ${code%%$'\n'*}"
    return 1
  }
  if [ "$code" != 200 ]; then
    echo "fetching $1: HTTP $code"
    return 1
  fi
  size="$(wc -c <"$2")"
  if ((size > MAX_BYTES)); then
    echo "fetching $1: more than $MAX_BYTES bytes"
    return 1
  fi
}
problem="$(fetch "$V4_URL" "$work/v4")" || report "failed: $problem" 1
problem="$(fetch "$V6_URL" "$work/v6")" || report "failed: $problem" 1
problem="$(fetch "$API_URL" "$work/api")" || report "failed: $problem" 1

result="$(/usr/bin/python3 -I "$LIB/cloudflare-ips-check.py" "$LIST" "$work/v4" "$work/v6" "$work/api" "$work/new" 2>&1)"
case $? in
  0) ;;
  1) report "$result" 1 ;;
  *) report "failed: ${result//$'\n'/ }" 1 ;;
esac

# ranges <file>: the ranges in a list, sorted, one per line.
ranges() { grep -v '^#' "$1" | grep . | sort; }
# entries [--permanent]: what the firewall's two sets hold, sorted.
entries() {
  {
    firewall-cmd "$@" --ipset=cloudflare-ipv4 --get-entries
    firewall-cmd "$@" --ipset=cloudflare-ipv6 --get-entries
  } 2>&1 | sort
}
# firewall <list>: firewall.sh cloudflare with that list; its output only on failure.
firewall() {
  local out
  out="$(bash "$LIB/firewall.sh" cloudflare "$1" 2>&1)" || {
    echo "${out//$'\n'/ }" | tail -c 300
    return 1
  }
}

done_what=""
if [[ "$result" == changed:* ]]; then
  # The firewall first: if it fails, it gets the old list back and nothing
  # has changed.
  if ! problem="$(firewall "$work/new")"; then
    firewall "$LIST" >/dev/null || report "failed: $result, but the firewall took neither the new nor the old list: $problem. The firewall may be half-changed; run firewall.sh cloudflare by hand" 1
    report "failed: $result, but the firewall refused it ($problem); the old list is back in place" 1
  fi
  { install -m 644 "$work/new" "$LIST.new" && mv -f "$LIST.new" "$LIST"; } ||
    report "failed: $result; the firewall has it but $LIST could not be written. The next run tries again" 1
  done_what="; firewall updated"
fi

# The firewall, runtime and permanent, against the list (repairs a run that
# stopped half-way, or a hand-edited firewall).
want="$(ranges "$LIST")"
want_line="$(tr '\n' ' ' <<<"$want")"
want_line="${want_line% }"
if [ "$(entries)" != "$want" ] || [ "$(entries --permanent)" != "$want" ]; then
  problem="$(firewall "$LIST")" || report "failed: ${result%% (*}; the firewall differs from $LIST and could not be brought in line: $problem. The next run tries again" 1
  [ -n "$done_what" ] || done_what="; firewall brought in line with the list"
fi

# Caddy: buygo-web reads CLOUDFLARE_IPS from env/web.env when it starts.
# deploy.sh writes that line from $LIST; here, when the running Caddy has
# another list, the same line is replaced and buygo-web restarted, by fixed
# commands run as deploy (a deployment at the same time is waited for). A list
# Caddy would refuse is not put in place.
# shellcheck disable=SC2016 # for the shell run as deploy
CADDY_UPDATE='set -euo pipefail
cd /opt/buygo/deploy
exec 9>>.ci-entry.lock
flock -w 900 9 || { echo "a deployment is still running"; exit 1; }
podman exec -e "CLOUDFLARE_IPS=$1" buygo-web caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1 9>&- ||
  { echo "Caddy refuses this list (caddy validate)"; exit 1; }
umask 077
{ grep -v "^CLOUDFLARE_IPS=" env/web.env || true; printf "CLOUDFLARE_IPS=%s\n" "$1"; } >env/web.env.cloudflare
mv -f env/web.env.cloudflare env/web.env
systemctl --user restart buygo-web 9>&-'
running="$(as_deploy podman container inspect --format '{{.State.Running}}' buygo-web 2>/dev/null)"
if [ "$running" != true ]; then
  done_what="$done_what; buygo-web is not running (deploy.sh uses the list when it starts it)"
else
  caddy_ranges() { as_deploy podman exec buygo-web printenv CLOUDFLARE_IPS 2>/dev/null | tr ' ' '\n' | grep . | sort; }
  if [ "$(caddy_ranges)" != "$want" ]; then
    problem="$(as_deploy bash -c "$CADDY_UPDATE" _ "$want_line" 2>&1)" ||
      report "failed: ${result%% (*}$done_what, but buygo-web still has another list (${problem//$'\n'/ }): the firewall and $LIST have this one. The next run tries again" 1
    sleep 2
    [ "$(caddy_ranges)" = "$want" ] ||
      report "failed: ${result%% (*}$done_what, but buygo-web was restarted and does not have the list: the firewall and $LIST have it. The next run tries again" 1
    done_what="$done_what; buygo-web restarted"
  fi
fi
report "$result$done_what"
