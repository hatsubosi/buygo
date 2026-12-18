#!/bin/bash
# The host's firewall, run by root: by the administrator, and by the weekly
# cloudflare-ips-update.sh. Both use the copy in /usr/local/lib/buygo, owned by
# root (launch-checklist.md); never one the deploy user can change. Who may
# reach the site:
#
#   sudo /usr/local/lib/buygo/firewall.sh cloudflare   only Cloudflare, for a site behind its proxy
#   sudo /usr/local/lib/buygo/firewall.sh direct       everyone, for a site without Cloudflare
#
# Connections to 80 and 443 are forwarded to 8080 and 8443, the ports an
# ordinary user's containers may open. Those two stay closed from outside, and
# SSH is left as it is. Running it again replaces the earlier choice.
#
# cloudflare reads Cloudflare's addresses from /etc/buygo/cloudflare-ips.txt,
# the host's one list, which Caddy uses too (deploy.sh) and the weekly job
# keeps current. The job passes a second argument, the list to use instead.
set -euo pipefail
MODE="${1:-}"
LIST="${2:-/etc/buygo/cloudflare-ips.txt}"
case "$MODE" in
  cloudflare)
    [ -r "$LIST" ] || {
      echo "There is no $LIST (launch-checklist.md, section 4)." >&2
      exit 1
    }
    ranges="$(grep -v '^#' "$LIST" | grep .)"
    ;;
  direct) ;;
  *)
    echo "usage: sudo firewall.sh cloudflare|direct" >&2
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
