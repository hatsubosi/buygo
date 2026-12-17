#!/bin/bash
# The host's firewall, run by the administrator (not by the deploy user). Who
# may reach the site:
#
#   sudo ./firewall.sh cloudflare   only Cloudflare, for a site behind its proxy
#   sudo ./firewall.sh direct       everyone, for a site without Cloudflare
#
# Connections to 80 and 443 are forwarded to 8080 and 8443, the ports an
# ordinary user's containers may open. Those two stay closed from outside, and
# SSH is left as it is. Running it again replaces the earlier choice; with
# cloudflare, do so after a change to cloudflare-ips.txt, which it reads.
set -euo pipefail
cd "$(dirname "$0")"
MODE="${1:-}"
case "$MODE" in
  cloudflare) ranges="$(grep -v '^#' cloudflare-ips.txt | grep .)" ;;
  direct) ;;
  *)
    echo "usage: sudo ./firewall.sh cloudflare|direct" >&2
    exit 2
    ;;
esac
[ "$(id -u)" = 0 ] || { echo "Run it with sudo." >&2; exit 1; }

fw() { firewall-cmd --permanent "$@" >/dev/null; }

# rule <ipv4|ipv6> <source, or nothing> <port> <port to forward to>
rule() {
  echo "rule family=\"$1\"$2 forward-port port=\"$3\" protocol=\"tcp\" to-port=\"$4\""
}

# close <ipv4|ipv6>: takes away what either choice set up before.
close() {
  local source
  for source in "" " source ipset=\"cloudflare-$1\""; do
    fw --remove-rich-rule="$(rule "$1" "$source" 80 8080)" 2>/dev/null || true
    fw --remove-rich-rule="$(rule "$1" "$source" 443 8443)" 2>/dev/null || true
  done
  fw --delete-ipset="cloudflare-$1" 2>/dev/null || true
}

# open <ipv4|ipv6> <source, or nothing>
open() {
  fw --add-rich-rule="$(rule "$1" "$2" 80 8080)"
  fw --add-rich-rule="$(rule "$1" "$2" 443 8443)"
}

# list <ipv4|ipv6> <inet|inet6> <ranges>: the addresses the rules refer to.
list() {
  local range
  fw --new-ipset="cloudflare-$1" --type=hash:net --option=family="$2"
  while IFS= read -r range; do
    fw --ipset="cloudflare-$1" --add-entry="$range"
  done <<<"$3"
}

close ipv4
close ipv6
if [ "$MODE" = cloudflare ]; then
  list ipv4 inet "$(grep -v : <<<"$ranges")"
  list ipv6 inet6 "$(grep : <<<"$ranges")"
  open ipv4 ' source ipset="cloudflare-ipv4"'
  open ipv6 ' source ipset="cloudflare-ipv6"'
else
  open ipv4 ""
  open ipv6 ""
fi
# AlmaLinux opens its web console's port by default; nothing here uses it.
fw --remove-service=cockpit 2>/dev/null || true
firewall-cmd --reload
firewall-cmd --list-all
