#!/bin/bash
# Shows whether this host is healthy, in one screen. Run as the deploy user
# (sudo -iu deploy), by hand:
#
#   /opt/buygo/deploy/status.sh
#
# Every item is judged OK or ATTENTION; the last line says "all ok" or
# "ATTENTION: <n> item(s)", and the exit status is 0 or 1 to match, so that a
# notification could call it later. It only reads: it changes nothing, needs no
# root and prints nothing from .env except the site's address. What each line
# means is in deploy/README.md (備份與還原, 每週看一次).
#
# Only the rehearsal sets these (its host cannot reach its own public name, and
# its Caddy signs certificates that last 12 hours):
#   BUYGO_STATUS_CONNECT_TO=<host:port>  where to send the check of the site's address
#   BUYGO_STATUS_MIN_CERT_DAYS=<days>    the fewest days a certificate may have left (14)
#   BUYGO_STATUS_IMAGES_MAX_BYTES, BUYGO_STATUS_IMAGES_MAX_OBJECTS   the two limits below
set -euo pipefail

# A replaced cover or product picture stays in the bucket until someone runs
# prune-images.sh. R2's free allowance is 10 GB; at or past either limit below,
# `pictures stored` is ATTENTION; the README (每週看一次) says what to do. The listing is
# one request per 1000 objects, seconds at most, and list_images stops it
# after IMAGES_LIST_SECONDS whatever it is doing.
IMAGES_MAX_BYTES="${BUYGO_STATUS_IMAGES_MAX_BYTES:-5000000000}"
IMAGES_MAX_OBJECTS="${BUYGO_STATUS_IMAGES_MAX_OBJECTS:-20000}"
IMAGES_LIST_SECONDS=60

cd "$(dirname "$0")"
. ./lib.sh

now="$(date -u +%s)"
out="$(mktemp "${TMPDIR:-/tmp}/buygo-status.XXXXXX")"
trap 'rm -f "$out"' EXIT
# Every line goes through here, so that the ATTENTION ones are counted.
emit() { tee -a "$out"; }

judge_deployed deployed.log | emit
judge_backup backup.log "$now" | emit
judge_prune prune.log prune-hold "$now" | emit
judge_cloudflare cloudflare-ips.log "$now" | emit

# Containers and units: the three that always run, and the storage when the
# images are kept on this host.
names=(db api web)
units=(buygo-pod buygo-db buygo-api buygo-web)
if own_storage; then
  names+=(storage)
  units+=(buygo-storage)
fi
listing="$(podman ps -a --format '{{.Names}}	{{.Status}}' 2>/dev/null || true)"
for name in "${names[@]}"; do
  state="$(printf '%s\n' "$listing" | awk -F '\t' -v n="buygo-$name" '$1 == n { print $2 }')"
  judge_container "buygo-$name" "$state" | emit
done
for unit in "${units[@]}"; do
  active="$(systemctl --user show -p ActiveState --value "$unit" 2>/dev/null || true)"
  restarts="$(systemctl --user show -p NRestarts --value "$unit" 2>/dev/null || true)"
  judge_unit "$unit" "$active" "$restarts" | emit
done

# Disk: where /opt/buygo is, and where Podman keeps its volumes.
used() { df -P "$1" 2>/dev/null | awk 'NR == 2 { sub("%", "", $5); print $5 }'; }
judge_disk "/opt/buygo" "$(used /opt/buygo)" | emit
volumes="$(podman info --format '{{.Store.VolumePath}}' 2>/dev/null || true)"
if [ -n "$volumes" ] && [ -d "$volumes" ]; then
  judge_disk "Podman volumes" "$(used "$volumes")" | emit
fi
# The pictures in the image bucket (R2, or the storage container here): how
# many, how much room. The listing may fail or be slow; the rest still runs.
listing_status=0
listing="$(list_images "$IMAGES_LIST_SECONDS")" || listing_status=$?
judge_images "$listing_status" "$listing" "$IMAGES_MAX_BYTES" "$IMAGES_MAX_OBJECTS" "$IMAGES_LIST_SECONDS" | emit
say_info "memory: $(free -m | awk '/^Mem:/ { mem = $3 " of " $2 } /^Swap:/ { swap = $3 " of " $2 } END { print mem " MiB used, swap " swap " MiB used" }')" | emit

# The site, through its real address: the same path a visitor's browser takes
# (through Cloudflare, when it is in front). The API answers /health, and the
# proxy passes /api/health to it with the prefix removed (site.conf).
origin="$(setting BUYGO_SITE_ORIGIN)"
connect=()
if [ -n "${BUYGO_STATUS_CONNECT_TO:-}" ]; then connect=(--connect-to "::$BUYGO_STATUS_CONNECT_TO"); fi
code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 ${connect[@]+"${connect[@]}"} "$origin/api/health" 2>/dev/null || true)"
judge_site "$origin" "$code" | emit
# The home page, with the link preview tags the web server fills in.
# curl writes the status on a line after the page; a curl that fails counts as 000.
home="$(curl -s --max-time 10 -w '\n%{http_code}' ${connect[@]+"${connect[@]}"} "$origin/" 2>/dev/null)" || home=$'\n000'
judge_preview "$origin" "${home##*$'\n'}" "${home%$'\n'*}" | emit

# The certificate Caddy itself holds, asked on this machine (8443, the port
# the firewall forwards 443 to): the one in front of the origin is
# Cloudflare's, which renews itself, and this one is what expires when
# Caddy's renewal breaks.
case "$origin" in
  https://*)
    host="${origin#https://}"
    host="${host%%[/:]*}"
    days=""
    end="$(echo | openssl s_client -connect 127.0.0.1:8443 -servername "$host" 2>/dev/null |
      openssl x509 -noout -enddate 2>/dev/null || true)"
    if [ -n "$end" ] && end_epoch="$(date -d "${end#notAfter=}" +%s 2>/dev/null)"; then
      days=$(((end_epoch - now) / 86400))
    fi
    judge_certificate "$days" "${BUYGO_STATUS_MIN_CERT_DAYS:-14}" | emit
    ;;
esac

count="$(grep -c '^ATTENTION' "$out" || true)"
if [ "$count" = 0 ]; then
  echo "all ok"
else
  echo "ATTENTION: $count item(s)"
  exit 1
fi
