#!/bin/bash
# Tests which lists of Cloudflare's addresses the host's weekly job accepts
# (cloudflare-ips-check.py). Needs only bash 3.2 or later and python3; no
# host, no network, no firewall.
#
#   bash deploy/test-cloudflare-ips.sh
#
# Not covered: fetching (HTTPS, certificates, redirects, sizes) and applying
# the list to the firewall and Caddy. The rehearsal covers those (README.md,
# 在本機演練).
set -u
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-cloudflare-ips-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT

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

# The list in use: Cloudflare's on 2026-12-18 (22 ranges), as in the repo.
grep -v '^#' "$here/cloudflare-ips.txt" >"$work/in-use"
V4="$(grep -v : "$work/in-use")"
V6="$(grep : "$work/in-use")"

# json <lines>: them as a JSON array of strings.
json() { [ -z "$1" ] || awk '{ printf "%s\"%s\"", (NR > 1 ? "," : ""), $0 }' <<<"$1"; }

# run <v4 text> <v6 text> [<API's v4> <API's v6>]: the checker's line and exit
# status for what the sources published (the API the same as the text lists
# unless given), and whether it wrote a new list.
run() {
  local api_v4="${3-$1}" api_v6="${4-$2}" line status
  printf '%s' "$1" >"$work/v4"
  printf '%s' "$2" >"$work/v6"
  printf '{"result":{"ipv4_cidrs":[%s],"ipv6_cidrs":[%s],"etag":"x"},"success":true,"errors":[],"messages":[]}' \
    "$(json "$api_v4")" "$(json "$api_v6")" >"$work/api"
  rm -f "$work/new"
  line="$(python3 -I "$here/cloudflare-ips-check.py" "$work/in-use" "$work/v4" "$work/v6" "$work/api" "$work/new")"
  status=$?
  if [ -e "$work/new" ]; then
    echo "$status $line [written]"
  else
    echo "$status $line"
  fi
}

# The same list.
check "the list in use again" "0 unchanged (22 ranges) [written]" "$(run "$V4" "$V6")"
check "a line break at the end" "0 unchanged (22 ranges) [written]" "$(run "$V4"$'\n' "$V6"$'\n' "$V4" "$V6")"
check "another order" "0 unchanged (22 ranges) [written]" "$(run "$(sort <<<"$V4")" "$(sort -r <<<"$V6")")"
run "$V4" "$V6" >/dev/null
check "the new list holds the ranges" "$(cat "$work/in-use")" "$(grep -v '^#' "$work/new")"

# Small changes go through.
check "one range added" "0 changed: added 1.1.1.0/24; removed none [written]" \
  "$(run "$V4"$'\n'"1.1.1.0/24" "$V6")"
check "one IPv6 range added" "0 changed: added 2a09:bac0::/29; removed none [written]" \
  "$(run "$V4" "$V6"$'\n'"2a09:bac0::/29")"
check "four removed (a fifth of 22)" \
  "0 changed: added none; removed 173.245.48.0/20, 103.21.244.0/22, 103.22.200.0/22, 103.31.4.0/22 [written]" \
  "$(run "$(sed 1,4d <<<"$V4")" "$V6")"
check "five added" "0 changed: added 1.1.1.0/24, 1.1.2.0/24, 1.1.3.0/24, 1.1.4.0/24, 1.1.5.0/24; removed none [written]" \
  "$(run "$V4"$'\n'"1.1.1.0/24"$'\n'"1.1.2.0/24"$'\n'"1.1.3.0/24"$'\n'"1.1.4.0/24"$'\n'"1.1.5.0/24" "$V6")"
check "a documentation range (the rehearsal's)" "0 changed: added 198.51.100.30/32; removed none [written]" \
  "$(run "$V4"$'\n'"198.51.100.30/32" "$V6")"

# Broken or hostile lists change nothing.
check "empty" "1 refused: the IPv4 text list has no IPv4 ranges" "$(run "" "")"
check "IPv4 missing" "1 refused: the IPv4 text list has no IPv4 ranges" "$(run "" "$V6")"
check "IPv6 missing" "1 refused: the IPv6 text list has no IPv6 ranges" "$(run "$V4" "")"
check "garbage" "1 refused: not an IPv4 range: '<html><body>Moved</body></html>'" \
  "$(run "<html><body>Moved</body></html>" "$V6")"
check "an empty line" "1 refused: the IPv4 text list has a line that is not just a range: ''" \
  "$(run "$V4"$'\n\n'"1.1.1.0/24" "$V6")"
check "a space after a range" "1 refused: the IPv4 text list has a line that is not just a range: '1.1.1.0/24 '" \
  "$(run "$V4"$'\n'"1.1.1.0/24 " "$V6")"
check "not ASCII" "1 refused: the IPv4 text list is not ASCII text" "$(run "$V4"$'\n'"1.1.1.0／24" "$V6")"
check "an address without a prefix" "1 refused: not an IPv4 range: '1.1.1.1'" "$(run "$V4"$'\n'"1.1.1.1" "$V6")"
check "a netmask instead of a prefix" "1 refused: not an IPv4 range: '1.1.1.0/255.255.255.0'" \
  "$(run "$V4"$'\n'"1.1.1.0/255.255.255.0" "$V6")"
check "host bits set" "1 refused: not an IPv4 range: '1.1.1.1/24'" "$(run "$V4"$'\n'"1.1.1.1/24" "$V6")"
check "IPv6 in the IPv4 list" "1 refused: not an IPv4 range: '2001:db8::/32'" "$(run "$V4"$'\n'"2001:db8::/32" "$V6")"
check "the default route" "1 refused: a default route: 0.0.0.0/0" "$(run "$V4"$'\n'"0.0.0.0/0" "$V6")"
check "the IPv6 default route" "1 refused: a default route: ::/0" "$(run "$V4" "$V6"$'\n'"::/0")"
check "half the Internet" "1 refused: broader than /12: 0.0.0.0/1" "$(run "$V4"$'\n'"0.0.0.0/1" "$V6")"
check "a /11" "1 refused: broader than /12: 104.0.0.0/11" "$(run "$V4"$'\n'"104.0.0.0/11" "$V6")"
check "an IPv6 /23" "1 refused: broader than /24: 2a00::/23" "$(run "$V4" "$V6"$'\n'"2a00::/23")"
check "a private range" "1 refused: not a public range: 10.1.0.0/16 (within 10.0.0.0/8)" "$(run "$V4"$'\n'"10.1.0.0/16" "$V6")"
check "another private range" "1 refused: not a public range: 192.168.1.0/24 (within 192.168.0.0/16)" \
  "$(run "$V4"$'\n'"192.168.1.0/24" "$V6")"
check "loopback" "1 refused: not a public range: 127.0.0.1/32 (within 127.0.0.0/8)" "$(run "$V4"$'\n'"127.0.0.1/32" "$V6")"
check "link-local" "1 refused: not a public range: 169.254.1.0/24 (within 169.254.0.0/16)" \
  "$(run "$V4"$'\n'"169.254.1.0/24" "$V6")"
check "multicast" "1 refused: not a public range: 239.1.0.0/16 (within 224.0.0.0/4)" "$(run "$V4"$'\n'"239.1.0.0/16" "$V6")"
check "shared address space" "1 refused: not a public range: 100.64.0.0/16 (within 100.64.0.0/10)" \
  "$(run "$V4"$'\n'"100.64.0.0/16" "$V6")"
check "IPv6 loopback" "1 refused: not a public range: ::1/128 (outside 2000::/3)" "$(run "$V4" "$V6"$'\n'"::1/128")"
check "IPv6 unique local" "1 refused: not a public range: fd00::/32 (outside 2000::/3)" "$(run "$V4" "$V6"$'\n'"fd00::/32")"
check "IPv6 link-local" "1 refused: not a public range: fe80::/64 (outside 2000::/3)" "$(run "$V4" "$V6"$'\n'"fe80::/64")"
check "IPv6 multicast" "1 refused: not a public range: ff02::/32 (outside 2000::/3)" "$(run "$V4" "$V6"$'\n'"ff02::/32")"
check "a range twice" "1 refused: the IPv4 text list lists 1.1.1.0/24 twice" \
  "$(run "$V4"$'\n'"1.1.1.0/24"$'\n'"1.1.1.0/24" "$V6")"
check "five removed (more than a fifth of 22)" \
  "1 refused: it removes 5 of the 22 ranges in use, more than 4: 173.245.48.0/20, 103.21.244.0/22, 103.22.200.0/22, 103.31.4.0/22, 141.101.64.0/18" \
  "$(run "$(sed 1,5d <<<"$V4")" "$V6")"
check "most removed" \
  "1 refused: it removes 21 of the 22 ranges in use, more than 4: $(sed 1d "$work/in-use" | paste -sd, - | sed 's/,/, /g')" \
  "$(run "$(head -n 1 <<<"$V4")" "2001:db8::/32")"
check "six added" "1 refused: it adds 6 ranges, more than 5: 1.1.1.0/24, 1.1.2.0/24, 1.1.3.0/24, 1.1.4.0/24, 1.1.5.0/24, 1.1.6.0/24" \
  "$(run "$V4"$'\n'"1.1.1.0/24"$'\n'"1.1.2.0/24"$'\n'"1.1.3.0/24"$'\n'"1.1.4.0/24"$'\n'"1.1.5.0/24"$'\n'"1.1.6.0/24" "$V6")"
check "replaced wholesale" "1 refused: it removes 22 of the 22 ranges in use, more than 4: $(paste -sd, - <"$work/in-use" | sed 's/,/, /g')" \
  "$(run "1.1.1.0/24" "2001:db8::/32")"
many="$(for i in $(seq 1 51); do echo "1.1.$i.0/24"; done)"
check "more than 50 of a family" "1 refused: the IPv4 text list has 51 IPv4 ranges, more than 50" "$(run "$many" "$V6")"

# The two sources must agree.
check "the API has one more" \
  "1 refused: the text lists and the API disagree: only in the text lists none; only in the API 1.1.1.0/24" \
  "$(run "$V4" "$V6" "$V4"$'\n'"1.1.1.0/24" "$V6")"
check "the text lists have one more" \
  "1 refused: the text lists and the API disagree: only in the text lists 2a09:bac0::/29; only in the API none" \
  "$(run "$V4" "$V6"$'\n'"2a09:bac0::/29" "$V4" "$V6")"
check "the API is refused on its own" "1 refused: not a public range: 10.1.0.0/16 (within 10.0.0.0/8)" \
  "$(run "$V4" "$V6" "$V4"$'\n'"10.1.0.0/16" "$V6")"
printf '%s' "$V4" >"$work/v4"
printf '%s' "$V6" >"$work/v6"
for answer in '{"result":null,"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}' \
  'not json' '' '{"result":{"ipv4_cidrs":["1.1.1.0/24"],"ipv6_cidrs":[7]},"success":true}'; do
  printf '%s' "$answer" >"$work/api"
  check "the API answered ${answer:0:30}" "refused: the API's answer is not a successful list of ranges" \
    "$(python3 -I "$here/cloudflare-ips-check.py" "$work/in-use" "$work/v4" "$work/v6" "$work/api" "$work/new")"
done

# The list in use must be readable.
printf '%s' "$V4" >"$work/v4"
check "no list in use" "2" "$(python3 -I "$here/cloudflare-ips-check.py" "$work/missing" "$work/v4" "$work/v6" "$work/api" "$work/new" >/dev/null; echo $?)"
echo "# only a comment" >"$work/empty"
check "an empty list in use" "error: the list in use ($work/empty) is unreadable: no ranges" \
  "$(python3 -I "$here/cloudflare-ips-check.py" "$work/empty" "$work/v4" "$work/v6" "$work/api" "$work/new")"

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
