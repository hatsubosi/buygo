#!/bin/bash
# Makes the rehearsal's stand-in for Cloudflare publish a list of addresses,
# as its text lists (ips-v4, ips-v6) and its API (client/v4/ips), for the
# host's weekly job (cloudflare-ips-update.sh) to fetch:
#
#   deploy/rehearsal/source.sh <list>
#
# <list> is a file on this machine in the form of deploy/cloudflare-ips.txt.
# Then run the job on the host: docker exec buygo-rehearsal-host systemctl
# start buygo-cloudflare-ips.service
set -euo pipefail
list="$(grep -v '^#' "${1:?usage: deploy/rehearsal/source.sh <list>}" | grep .)"
v4="$(grep -v : <<<"$list" || true)"
v6="$(grep : <<<"$list" || true)"
# json <lines>: them as a JSON array of strings.
json() { [ -z "$1" ] || awk '{ printf "%s\"%s\"", (NR > 1 ? "," : ""), $0 }' <<<"$1"; }
api="{\"result\":{\"ipv4_cidrs\":[$(json "$v4")],\"ipv6_cidrs\":[$(json "$v6")],\"etag\":\"rehearsal\"},\"success\":true,\"errors\":[],\"messages\":[]}"
# put <name> <content>: a file the stand-in serves.
put() { printf '%s' "$2" | docker exec -i buygo-rehearsal-cloudflare sh -c "mkdir -p /srv/source/client/v4 && cat >/srv/source/$1"; }
put ips-v4 "$v4"
put ips-v6 "$v6"
put client/v4/ips "$api"
