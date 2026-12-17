#!/bin/bash
# Fails when Cloudflare's published addresses differ from the ones in
# deploy/cloudflare-ips.txt, and prints the difference.
set -euo pipefail
cd "$(dirname "$0")/.."

published="$(
  for list in ips-v4 ips-v6; do
    curl -fsS --max-time 20 "https://www.cloudflare.com/$list"
    echo
  done | grep . | sort
)"
ours="$(grep -v '^#' deploy/cloudflare-ips.txt | grep . | sort)"

if ! diff <(echo "$ours") <(echo "$published"); then
  echo "deploy/cloudflare-ips.txt is out of date (< ours, > Cloudflare's)." >&2
  echo "Update it, deploy, and run firewall.sh cloudflare on the host again." >&2
  exit 1
fi
echo "deploy/cloudflare-ips.txt is up to date."
