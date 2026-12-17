#!/bin/bash
# The host's firewall, run by the administrator (not by the deploy user):
#
#   sudo ./firewall.sh
#
# Needs cloudflare-ips.txt beside it. Cloudflare, and nobody else, reaches the
# site: its connections to 80 and 443 are forwarded to 8080 and 8443, the ports
# an ordinary user's containers may open. Those two stay closed from outside.
# SSH is left as it is. Run it again after a change to cloudflare-ips.txt.
set -euo pipefail
cd "$(dirname "$0")"
[ "$(id -u)" = 0 ] || { echo "Run it with sudo." >&2; exit 1; }

ranges="$(grep -v '^#' cloudflare-ips.txt | grep .)"
v4="$(grep -v : <<<"$ranges")"
v6="$(grep : <<<"$ranges")"

fw() { firewall-cmd --permanent "$@" >/dev/null; }

# rule <ipv4|ipv6> <port> <port to forward to>
rule() {
  echo "rule family=\"$1\" source ipset=\"cloudflare-$1\" forward-port port=\"$2\" protocol=\"tcp\" to-port=\"$3\""
}

# site <ipv4|ipv6> <inet|inet6> <ranges>: replaces the rules and the list.
site() {
  local set="cloudflare-$1" range
  fw --remove-rich-rule="$(rule "$1" 80 8080)" 2>/dev/null || true
  fw --remove-rich-rule="$(rule "$1" 443 8443)" 2>/dev/null || true
  fw --delete-ipset="$set" 2>/dev/null || true
  fw --new-ipset="$set" --type=hash:net --option=family="$2"
  while IFS= read -r range; do
    fw --ipset="$set" --add-entry="$range"
  done <<<"$3"
  fw --add-rich-rule="$(rule "$1" 80 8080)"
  fw --add-rich-rule="$(rule "$1" 443 8443)"
}

site ipv4 inet "$v4"
site ipv6 inet6 "$v6"
# AlmaLinux opens its web console's port by default; nothing here uses it.
fw --remove-service=cockpit 2>/dev/null || true
firewall-cmd --reload
firewall-cmd --list-all
