#!/bin/bash
# Tests the link preview tags of the site: deploy/site.conf filling in
# web/src/index.html, with a stand-in for the API. It starts the real Caddy
# image with deploy/Caddyfile, and checks the page a visitor gets when the API
# has tags, has none, refuses, is gone or does not answer, and when the page's
# template fails. Needs bash 3.2 or later and Docker; no host, no database.
#
#   bash deploy/test-preview-page.sh
#
# BUYGO_PREVIEW_PAGE=<file> tests another index.html, the built one above all
# (web/dist/buygo-web/browser/index.html).
#
# The stand-in API is a second Caddy. The ID in the path picks its answer (the
# *_ID names below), and its access log tells what reached it. Requests are sent
# by curl in a container on the test network; no port is published.
#
# Not covered: the real API (its own tests), Caddyfile.prod beyond
# `caddy validate`, and what the chat services do with the tags.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
page="${BUYGO_PREVIEW_PAGE:-$here/../web/src/index.html}"
[ -f "$page" ] || { echo "no such page: $page"; exit 1; }
CADDY_IMAGE="${CADDY_IMAGE:-caddy:2.11-alpine}"
CURL_IMAGE="${CURL_IMAGE:-curlimages/curl:latest}"

work="$(mktemp -d "${TMPDIR:-/tmp}/buygo-preview-test.XXXXXX")"
work="$(cd "$work" && pwd -P)"
name="buygo-pvtest-$$"
net="$name-net" site="$name-site" api="$name-api" curler="$name-curl"
cleanup() {
  docker unpause "$api" >/dev/null 2>&1
  docker rm -f "$site" "$api" "$curler" >/dev/null 2>&1
  docker network rm "$net" >/dev/null 2>&1
  rm -rf "$work"
}
trap cleanup EXIT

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
# yesno <command>...: yes when the command succeeds, no when not.
yesno() { if "$@"; then echo yes; else echo no; fi; }

ORIGIN=https://buygo.example
CSP="default-src 'self'; script-src 'self'"
HIDDEN_ID=00000000-0000-4000-8000-000000000204
NOTFOUND_ID=00000000-0000-4000-8000-000000000404
LIMITED_ID=00000000-0000-4000-8000-000000000429
BROKEN_ID=00000000-0000-4000-8000-000000000500
DOWN_ID=00000000-0000-4000-8000-000000000503
CARD_ID=00000000-0000-4000-8000-000000000201
SEEN_ID=abcdef00-0000-4000-8000-00000000000a
PRODUCT_ID=ABCDEF00-0000-4000-8000-00000000000b

# The tags the stand-in API gives for CARD_ID. The text after the marker is what
# a hostile name could hold if the API did not escape it.
# shellcheck disable=SC2016 # must arrive unexpanded
HOSTILE='{{env "HOME"}} <!--% env "HOME" %--> {env.HOME} {http.request.uri}'
FRAGMENT="<meta property=\"og:title\" content='card-marker $HOSTILE' />"
# The API gives each page its own address: here one answer per path and p, so
# the page shows which of them the site asked for.
# og_url <path>
og_url() { printf '<meta property="og:url" content="%s%s" />' "$ORIGIN" "$1"; }
# b64 <path>: the header value of the card whose address is that path.
b64() { printf '%s%s' "$FRAGMENT" "$(og_url "$1")" | base64 | tr -d '\n'; }
B64="$(b64 "/g/$CARD_ID")"

# The site's files: the page, and stand-ins for files of the build.
mkdir -p "$work/srv/docs/api"
cp "$page" "$work/srv/index.html"
cp "$page" "$work/page.html"
echo 'console.log(1)' >"$work/srv/main-AbCd1234.js"
echo 'console.log(2)' >"$work/srv/theme-init.js"
echo '# API' >"$work/srv/docs/api/api.md"

cat >"$work/api.Caddyfile" <<EOF
{
	auto_https off
	admin off
}
:8080 {
	log {
		output stdout
		format json
	}
	@product {
		path /preview/g/$CARD_ID
		query p=$PRODUCT_ID
	}
	handle @product {
		header X-Buygo-Preview "$(b64 "/g/$CARD_ID/p/$PRODUCT_ID")"
		respond 204
	}
	@card {
		path /preview/g/$CARD_ID
		query p=
	}
	handle @card {
		header X-Buygo-Preview "$B64"
		respond 204
	}
	@event {
		path /preview/e/$CARD_ID
		query p=
	}
	handle @event {
		header X-Buygo-Preview "$(b64 "/e/$CARD_ID")"
		respond 204
	}
	@notfound path /preview/g/$NOTFOUND_ID
	handle @notfound {
		respond "api says not found" 404
	}
	@limited path /preview/g/$LIMITED_ID
	handle @limited {
		header Retry-After 1
		respond "api says slow down" 429
	}
	@broken path /preview/g/$BROKEN_ID
	handle @broken {
		header Set-Cookie "from=api"
		respond "api says broken" 500
	}
	@down path /preview/g/$DOWN_ID
	handle @down {
		respond "api says unavailable" 503
	}
	handle /preview/* {
		respond 204
	}
	handle {
		# The placeholder reads the whole body, as the API does.
		respond "{http.request.body}" 200
	}
}
# Stands in for the image storage.
:8333 {
	respond "storage {path}" 200
}
EOF

# site_env <docker run arguments>...: docker run with the site's Caddy files and
# the settings both Caddyfiles read.
site_env() {
  docker run \
    -e BUYGO_SITE_ORIGIN="$ORIGIN" \
    -e BUYGO_IMAGE_PUBLIC_BASE_URL="$ORIGIN/images" \
    -e BUYGO_IMAGE_BUCKET=pictures \
    -v "$here/site.conf:/etc/caddy/site.conf:ro" \
    "$@"
}

# P1: both Caddyfiles load.
for f in Caddyfile Caddyfile.prod; do
  out="$(site_env --rm --name "$name-validate" -e CLOUDFLARE_IPS=192.0.2.0/24 \
    -v "$here/$f:/etc/caddy/Caddyfile:ro" "$CADDY_IMAGE" \
    caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile 2>&1)"
  status=$?
  check "P1 caddy validate accepts $f" 0 "$status"
  [ "$status" = 0 ] || echo "$out" | tail -5
done

docker network create "$net" >/dev/null || exit 1
docker run -d --name "$api" --network "$net" --network-alias api --network-alias storage \
  -v "$work/api.Caddyfile:/etc/caddy/Caddyfile:ro" "$CADDY_IMAGE" >/dev/null || exit 1
site_env -d --name "$site" --network "$net" \
  -v "$here/Caddyfile:/etc/caddy/Caddyfile:ro" -v "$work/srv:/srv:ro" "$CADDY_IMAGE" >/dev/null || exit 1
docker run -d --name "$curler" --network "$net" --user "$(id -u):$(id -g)" \
  -v "$work:/work" --entrypoint sleep "$CURL_IMAGE" 3600 >/dev/null || exit 1

# req <name> <path> [curl arguments]...: requests the site; leaves the headers
# in $work/<name>.h and the body in $work/<name>.b, prints the status.
req() {
  local out="$1" path="$2"
  shift 2
  rm -f "$work/$out.h" "$work/$out.b"
  : >"$work/$out.b"
  docker exec "$curler" curl -s --max-time 15 -D "/work/$out.h" -o "/work/$out.b" \
    -w '%{http_code}' "$@" "http://$site$path"
}
# header <name> <header>: the values of that answer's header.
header() { tr -d '\r' <"$work/$1.h" | grep -i "^$2:" | sed 's/^[^:]*: *//'; }
# headers <name>: the status line and every header but Date, sorted.
headers() { tr -d '\r' <"$work/$1.h" | grep -vi '^date:' | grep . | LC_ALL=C sort; }
# size <file>
size() { wc -c <"$1" | tr -d ' '; }
# has <name> <string>: "yes" when the body holds it.
has() { yesno grep -qF -- "$2" "$work/$1.b"; }
# same <file> <file>
same() { yesno cmp -s "$1" "$2"; }
# log <container>: what it has logged.
log() { docker logs "$1" 2>&1; }

for _ in $(seq 1 50); do
  [ "$(req ready /theme-init.js)" = 200 ] &&
    docker exec "$curler" curl -s -o /dev/null "http://api:8080/ready" && break
  sleep 0.2
done

TITLE='property="og:title" content="BuyGo"'
IMAGE="property=\"og:image\" content=\"$ORIGIN/social-card.png\""

# P2: the API's tags are in the page, as text.
for p in "/g/$CARD_ID" "/e/$CARD_ID" "/g/$CARD_ID/p/anything" "/g/$CARD_ID/p/$PRODUCT_ID"; do
  check "P2 $p: status" 200 "$(req card "$p")"
  check "P2 $p: the decoded fragment, hostile text as written" yes "$(has card "$FRAGMENT")"
  check "P2 $p: not the generic title" no "$(has card "$TITLE")"
  check "P2 $p: not the brand image" no "$(has card "$IMAGE")"
  check "P2 $p: Content-Length is the body's" "$(size "$work/card.b")" "$(header card Content-Length)"
  # A segment that is no uuid has its group buy's address.
  address="$p"
  [ "$p" = "/g/$CARD_ID/p/anything" ] && address="/g/$CARD_ID"
  check "P2 $p: og:url is $address" yes "$(has card "$(og_url "$address")")"
done
req card-gz "/g/$CARD_ID" -H 'Accept-Encoding: gzip' >/dev/null
check "P2 gzip: compressed" gzip "$(header card-gz Content-Encoding)"
gzip -dc "$work/card-gz.b" >"$work/card-gz.plain"
req card "/g/$CARD_ID" >/dev/null
check "P2 gzip: the same page" yes "$(same "$work/card-gz.plain" "$work/card.b")"
req spoof "/g/$HIDDEN_ID" -H "X-Buygo-Preview: $B64" >/dev/null
check "P2 a visitor's own X-Buygo-Preview changes nothing" no "$(has spoof card-marker)"

# P3: one general card, byte for byte and header for header.
GENERIC="/g/$HIDDEN_ID /g/$NOTFOUND_ID /g/$LIMITED_ID /g/$BROKEN_ID /g/$DOWN_ID
/e/$HIDDEN_ID /g/not-a-uuid /g/$HIDDEN_ID/order /groupbuy/$HIDDEN_ID
/ /index.html /privacy /terms /orders /g /some/deep/route"
for enc in identity gzip; do
  req "ref-$enc" "/g/$HIDDEN_ID" -H "Accept-Encoding: $enc" >/dev/null
  check "P3 $enc: status line" "HTTP/1.1 200 OK" "$(head -n 1 "$work/ref-$enc.h" | tr -d '\r')"
  check "P3 $enc: no ETag" "" "$(header "ref-$enc" ETag)"
  check "P3 $enc: no Last-Modified" "" "$(header "ref-$enc" Last-Modified)"
  check "P3 $enc: Cache-Control" no-cache "$(header "ref-$enc" Cache-Control)"
  for p in $GENERIC; do
    req other "$p" -H "Accept-Encoding: $enc" >/dev/null
    check "P3 $enc $p: the same bytes" yes "$(same "$work/ref-$enc.b" "$work/other.b")"
    check "P3 $enc $p: the same headers" "$(headers "ref-$enc")" "$(headers other)"
  done
done
check "P3 generic title" yes "$(has ref-identity "$TITLE")"
check "P3 brand image at the site's address" yes "$(has ref-identity "$IMAGE")"
check "P3 the general card has no og:url" no "$(has ref-identity og:url)"
check "P3 no template action is left" no "$(has ref-identity '<!--%')"
check "P3 the security headers" yes "$(yesno grep -qF "$CSP" "$work/ref-identity.h")"
check "P3 gzip: compressed" gzip "$(header ref-gzip Content-Encoding)"

# P7 and, later, the same requests against the fallback page.
# conditional <label> <path> <file the body must equal>
conditional() {
  local h
  for h in 'Range: bytes=0-524288' 'Range: bytes=0-9' 'If-None-Match: "x"' 'If-None-Match: *' \
    'If-Modified-Since: Fri, 01 Jan 2100 00:00:00 GMT' 'If-Match: "x"' \
    'If-Unmodified-Since: Thu, 01 Jan 1970 00:00:01 GMT'; do
    check "$1 $2 with $h: 200" 200 "$(req cond "$2" -H "$h")"
    check "$1 $2 with $h: the whole page" yes "$(same "$3" "$work/cond.b")"
  done
}
req card "/g/$CARD_ID" >/dev/null
cp "$work/card.b" "$work/card.full"
conditional P7 "/g/$CARD_ID" "$work/card.full"
conditional P7 "/g/$HIDDEN_ID" "$work/ref-identity.b"
conditional P7 /privacy "$work/ref-identity.b"
conditional P7 / "$work/ref-identity.b"

# P8: what reaches the API.
visitor="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$curler")"
secret=(-H 'Cookie: session=visitor-secret' -H 'Authorization: Bearer visitor-secret' -H 'X-Forwarded-For: 203.0.113.9')
req seen "/g/$SEEN_ID/p/anything?utm=1&p=$PRODUCT_ID&x=%7B" "${secret[@]}" >/dev/null
sleep 0.5
log "$api" | grep -F "/preview/g/$SEEN_ID" >"$work/seen.log"
check "P8 one request reached the API" 1 "$(grep -c . "$work/seen.log")"
check "P8 path /preview/g/<uuid>, an empty p, none of the visitor's query" yes \
  "$(yesno grep -qF "\"uri\":\"/preview/g/$SEEN_ID?p=\"" "$work/seen.log")"
check "P8 method GET" yes "$(yesno grep -qF '"method":"GET"' "$work/seen.log")"
check "P8 no Cookie" no "$(yesno grep -qi '"Cookie"' "$work/seen.log")"
check "P8 no Authorization" no "$(yesno grep -qi '"Authorization"' "$work/seen.log")"
check "P8 X-Forwarded-For is the visitor's address" yes \
  "$(yesno grep -qF "\"X-Forwarded-For\":[\"$visitor\"]" "$work/seen.log")"
# The log does show the two headers when they arrive.
docker exec "$curler" curl -s -o /dev/null "${secret[@]}" "http://api:8080/preview/g/control"
sleep 0.5
log "$api" | grep -F '/preview/g/control' >"$work/control.log"
check "P8 control: a Cookie sent to the API is logged" yes "$(yesno grep -q '"Cookie"' "$work/control.log")"
check "P8 control: an Authorization sent to the API is logged" yes "$(yesno grep -q '"Authorization"' "$work/control.log")"

# The other routes.
check "P6 /g/x.js is 404" 404 "$(req x /g/x.js)"
check "P6 /x.css is 404" 404 "$(req x /x.css)"
check "P6 /docs/api/x.md is 404" 404 "$(req x /docs/api/x.md)"
check "P6 /docs/x.md is 404" 404 "$(req x /docs/x.md)"
for p in /main-AbCd1234.js /theme-init.js /docs/api/api.md; do
  check "P6 $p: 200" 200 "$(req asset "$p")"
  check "P6 $p: has an ETag" yes "$(yesno test -n "$(header asset ETag)")"
done
check "P6 the markdown type" "text/markdown; charset=utf-8" "$(header asset Content-Type)"
req asset /main-AbCd1234.js >/dev/null
check "P6 a hashed file is immutable" "public, max-age=31536000, immutable" "$(header asset Cache-Control)"
check "P6 If-None-Match on a file is still a 304" 304 \
  "$(req x /main-AbCd1234.js -H "If-None-Match: $(header asset ETag)")"
check "P6 Range on a file is still a 206" 206 "$(req x /main-AbCd1234.js -H 'Range: bytes=0-3')"
head -c 1048576 /dev/zero >"$work/at-limit"
head -c 1048577 /dev/zero >"$work/over-limit"
check "P6 /api with 1048576 bytes: 200" 200 "$(req x /api/x --data-binary @/work/at-limit)"
check "P6 /api with 1048577 bytes: 413" 413 "$(req x /api/x --data-binary @/work/over-limit)"
check "P6 /auth with 1048577 bytes: 413" 413 "$(req x /auth/x --data-binary @/work/over-limit)"
ID1=11111111-1111-4111-8111-111111111111
req x "/images/cover/$ID1/$ID1.jpg" >/dev/null
check "images: a cover's JPEG goes to the storage" "storage /pictures/cover/$ID1/$ID1.jpg" "$(cat "$work/x.b")"
for kind in product spec; do
  req x "/images/$kind/$ID1/$ID1.jpg" >/dev/null
  check "images: a $kind JPEG does not" yes "$(same "$work/x.b" "$work/ref-identity.b")"
done

# fallback <label> <path>: index.html as it is on disk ($work/srv/index.html),
# 200, with the page headers, with and without gzip.
fallback() {
  local label="$1" path="$2" enc out code seconds
  for enc in identity gzip; do
    out="$(req fb "$path" -H "Accept-Encoding: $enc" -w '%{http_code} %{time_total}')"
    code="${out%% *}"
    seconds="${out##* }"
    echo "     $label $path ($enc): $seconds s"
    check "$label $path $enc: 200" 200 "$code"
    check "$label $path $enc: within 3.5 s" yes "$(yesno awk -v s="$seconds" 'BEGIN { exit !(s < 3.5) }')"
    if [ "$(header fb Content-Encoding)" = gzip ]; then
      gzip -dc "$work/fb.b" >"$work/fb.plain"
    else
      cp "$work/fb.b" "$work/fb.plain"
    fi
    check "$label $path $enc: the raw index.html, once" yes "$(same "$work/srv/index.html" "$work/fb.plain")"
    if [ -n "$(header fb Content-Length)" ]; then
      check "$label $path $enc: Content-Length is the body's" "$(size "$work/fb.b")" "$(header fb Content-Length)"
    fi
    check "$label $path $enc: one Content-Security-Policy" 1 "$(header fb Content-Security-Policy | grep -c .)"
    check "$label $path $enc: Referrer-Policy" same-origin "$(header fb Referrer-Policy)"
    check "$label $path $enc: X-Content-Type-Options" nosniff "$(header fb X-Content-Type-Options)"
    check "$label $path $enc: Cache-Control" no-cache "$(header fb Cache-Control)"
    check "$label $path $enc: text/html" "text/html; charset=utf-8" "$(header fb Content-Type)"
  done
}

# P4: the API does not answer: accepting and silent, then gone.
docker pause "$api" >/dev/null
fallback "P4 silent API" "/g/$CARD_ID"
conditional "P4 silent API" "/g/$HIDDEN_ID" "$work/srv/index.html"
docker unpause "$api" >/dev/null
docker stop -t 1 "$api" >/dev/null
fallback "P4 no API" "/g/$CARD_ID"
fallback "P4 no API" "/e/$HIDDEN_ID"
conditional "P4 no API" "/g/$HIDDEN_ID" "$work/srv/index.html"
for p in /privacy / /g/not-a-uuid; do
  req x "$p" >/dev/null
  check "P4 no API: $p still has its tags" yes "$(same "$work/ref-identity.b" "$work/x.b")"
done

# P6, with the API gone.
check "P6 /api/x without the API is 502" 502 "$(req x /api/x)"
check "P6 /auth/x without the API is 502" 502 "$(req x /auth/x)"
sleep 0.5
log "$site" | grep -F '"level":"error"' >"$work/errors.log"
check "P6 the 502 of /api/x is logged at error level" yes \
  "$(yesno grep -qE '"uri":"/(api/)?x".*"status":502' "$work/errors.log")"
grep -E '"uri":"/(api/)?x".*"status":502' "$work/errors.log" | head -n 1 | cut -c 1-260 | sed 's/^/     /'
check "P6 the log line names the cause" yes \
  "$(yesno grep -qE '"uri":"/(api/)?x".*HTTP 502: dial' "$work/errors.log")"
check "P6 the 413s are not logged at error level" no "$(yesno grep -q '"status":413' "$work/errors.log")"
check "P6 /g/x.js is still 404" 404 "$(req x /g/x.js)"
check "P6 a file is still served" 200 "$(req x /theme-init.js)"
docker start "$api" >/dev/null
for _ in $(seq 1 50); do
  docker exec "$curler" curl -s -o /dev/null "http://api:8080/ready" && break
  sleep 0.2
done
req card "/g/$CARD_ID" >/dev/null
check "the card is back with the API" yes "$(has card card-marker)"

# P5: a template action that fails.
sed 's/with placeholder "/with placeholder 1 "/' "$work/page.html" >"$work/srv/index.html"
check "P5 the page is broken for this part" no "$(same "$work/page.html" "$work/srv/index.html")"
for p in "/g/$CARD_ID" "/g/$HIDDEN_ID" /g/not-a-uuid /privacy /; do
  fallback "P5 failing template" "$p"
done
conditional "P5 failing template" /privacy "$work/srv/index.html"
cp "$work/page.html" "$work/srv/index.html"
req x /privacy >/dev/null
check "P5 mended: the tags are back" yes "$(same "$work/ref-identity.b" "$work/x.b")"

echo "$((checks - fails)) of $checks passed"
[ "$fails" = 0 ]
