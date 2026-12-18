"""Checks a list of Cloudflare's addresses fetched by cloudflare-ips-update.sh
before anything on the host changes. Python 3 standard library only.

  python3 -I cloudflare-ips-check.py <list in use> <ips-v4> <ips-v6> <api.json> <new list>

<ips-v4> and <ips-v6> are Cloudflare's text lists, <api.json> its answer to
GET /client/v4/ips: both must give the same ranges. Prints one line:

  unchanged (22 ranges)                           exit 0, <new list> written
  changed: added 1.2.3.0/24; removed none         exit 0, <new list> written
  refused: <why>                                  exit 1, nothing written
  error: <why>                                    exit 2 (the list in use is unreadable)

The bounds below are why a broken or hijacked source cannot hand the host a
list that lets everyone in, or swap the list for another in one step.
"""

import ipaddress
import json
import re
import sys

# Cloudflare's broadest ranges today are a /13 (IPv4) and a /29 (IPv6); these
# leave room for one somewhat larger block, and refuse anything like /1.
MIN_PREFIX = {4: 12, 6: 24}
# 15 and 7 ranges today, nearly the same for ten years.
MAX_PER_FAMILY = 50
# Per run, compared with the list in use. Cloudflare adds a range or two at a
# time, long before using them; more than this is a source gone wrong.
MAX_ADDED = 5
# A fifth of the list in use, at least one.
REMOVED_SHARE = 5

# Never Cloudflare's: private, shared, loopback, link-local, multicast,
# reserved and "this network". IPv6 must be global unicast (2000::/3), which
# leaves out ::/8 (loopback, unspecified, mapped), fc00::/7, fe80::/10 and
# ff00::/8. Documentation ranges are let through: they reach no one, and the
# rehearsal's stand-in for Cloudflare uses 198.51.100.0/24.
NOT_PUBLIC_V4 = [
    ipaddress.ip_network(n)
    for n in (
        "0.0.0.0/8",
        "10.0.0.0/8",
        "100.64.0.0/10",
        "127.0.0.0/8",
        "169.254.0.0/16",
        "172.16.0.0/12",
        "192.168.0.0/16",
        "224.0.0.0/4",
        "240.0.0.0/4",
    )
]
GLOBAL_V6 = ipaddress.ip_network("2000::/3")


class Refused(Exception):
    pass


def network(text, family):
    """One range of the given family, or Refused."""
    shown = text[:60]
    # Address/prefix only: ip_network would also take a bare address or a mask.
    if not re.fullmatch(r"[0-9a-fA-F:.]+/[0-9]{1,3}", text):
        raise Refused(f"not an IPv{family} range: {shown!r}")
    try:
        net = ipaddress.ip_network(text, strict=True)
    except ValueError:
        raise Refused(f"not an IPv{family} range: {shown!r}") from None
    if net.version != family:
        raise Refused(f"not an IPv{family} range: {shown!r}")
    if net.prefixlen == 0:
        raise Refused(f"a default route: {net}")
    if net.prefixlen < MIN_PREFIX[family]:
        raise Refused(f"broader than /{MIN_PREFIX[family]}: {net}")
    if family == 4:
        for bad in NOT_PUBLIC_V4:
            if net.overlaps(bad):
                raise Refused(f"not a public range: {net} (within {bad})")
    elif not net.subnet_of(GLOBAL_V6):
        raise Refused(f"not a public range: {net} (outside {GLOBAL_V6})")
    return net


def ranges(items, family, source):
    """The checked ranges of one family from one source, in its order."""
    out = []
    for item in items:
        net = network(item, family)
        if net in out:
            raise Refused(f"{source} lists {net} twice")
        out.append(net)
    if not out:
        raise Refused(f"{source} has no IPv{family} ranges")
    if len(out) > MAX_PER_FAMILY:
        raise Refused(f"{source} has {len(out)} IPv{family} ranges, more than {MAX_PER_FAMILY}")
    return out


def text_list(path, family):
    try:
        with open(path, "rb") as f:
            raw = f.read()
        text = raw.decode("ascii")
    except (OSError, UnicodeDecodeError):
        raise Refused(f"the IPv{family} text list is not ASCII text") from None
    # One range per line; Cloudflare's lists end without a line break.
    lines = text.split("\n")
    if lines and lines[-1] == "":
        lines.pop()
    for line in lines:
        if line != line.strip() or line == "":
            raise Refused(f"the IPv{family} text list has a line that is not just a range: {line[:60]!r}")
    return ranges(lines, family, f"the IPv{family} text list")


def api_list(path):
    try:
        with open(path, "rb") as f:
            answer = json.loads(f.read().decode("utf-8"))
        result = answer["result"]
        v4, v6 = result["ipv4_cidrs"], result["ipv6_cidrs"]
        ok = answer["success"] is True and all(isinstance(x, str) for x in v4 + v6)
    except (OSError, UnicodeDecodeError, ValueError, KeyError, TypeError):
        ok = False
    if not ok:
        raise Refused("the API's answer is not a successful list of ranges")
    return ranges(v4, 4, "the API"), ranges(v6, 6, "the API")


def in_use(path):
    """The list on the host now: one range per line, # comments."""
    with open(path, encoding="ascii") as f:
        lines = [line.strip() for line in f]
    nets = [ipaddress.ip_network(x) for x in lines if x and not x.startswith("#")]
    if not nets:
        raise ValueError("no ranges")
    return nets


def names(nets):
    return ", ".join(str(n) for n in nets) or "none"


def check(current, v4_path, v6_path, api_path):
    """The new list and the line to print, or Refused."""
    v4, v6 = text_list(v4_path, 4), text_list(v6_path, 6)
    api_v4, api_v6 = api_list(api_path)
    if set(v4) != set(api_v4) or set(v6) != set(api_v6):
        only_text = (set(v4) | set(v6)) - (set(api_v4) | set(api_v6))
        only_api = (set(api_v4) | set(api_v6)) - (set(v4) | set(v6))
        raise Refused(
            f"the text lists and the API disagree: only in the text lists {names(sorted(only_text, key=str))}; "
            f"only in the API {names(sorted(only_api, key=str))}"
        )
    new = v4 + v6
    added = [n for n in new if n not in current]
    removed = [n for n in current if n not in new]
    may_remove = max(1, len(current) // REMOVED_SHARE)
    if len(removed) > may_remove:
        raise Refused(f"it removes {len(removed)} of the {len(current)} ranges in use, more than {may_remove}: {names(removed)}")
    if len(added) > MAX_ADDED:
        raise Refused(f"it adds {len(added)} ranges, more than {MAX_ADDED}: {names(added)}")
    if not added and not removed:
        return new, f"unchanged ({len(new)} ranges)"
    return new, f"changed: added {names(added)}; removed {names(removed)}"


def main(argv):
    if len(argv) != 6:
        print("usage: cloudflare-ips-check.py <list in use> <ips-v4> <ips-v6> <api.json> <new list>", file=sys.stderr)
        return 2
    _, current_path, v4_path, v6_path, api_path, out_path = argv
    try:
        current = in_use(current_path)
    except (OSError, UnicodeDecodeError, ValueError) as e:
        print(f"error: the list in use ({current_path}) is unreadable: {e}")
        return 2
    try:
        new, line = check(current, v4_path, v6_path, api_path)
    except Refused as e:
        print(f"refused: {e}")
        return 1
    with open(out_path, "w", encoding="ascii") as f:
        f.write("# Cloudflare's addresses, written by cloudflare-ips-update.sh. The firewall\n")
        f.write("# (firewall.sh cloudflare) and Caddy (deploy.sh) both use this list.\n")
        f.write("".join(f"{n}\n" for n in new))
    print(line)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
