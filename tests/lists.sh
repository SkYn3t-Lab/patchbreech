#!/bin/sh
# A package source that cannot be reached is said, never passed over.
#
#   sh tests/lists.sh <patchbreech for linux/amd64>
#
# apt, dnf and yum can end without an error after they passed over a source
# that did not answer, and what is found then comes from an old list or
# from none. In a throwaway container of each system this scans with
# --refresh twice: as the system is, where nothing may be said, and with
# one more source that refuses every connection, where the scan must say
# that this kind could not be checked. It needs Docker and the network, and
# changes nothing outside the containers. All of them run side by side.
PB=$(readlink -f "${1:?usage: lists.sh <patchbreech for linux/amd64>}")
docker info >/dev/null 2>&1 || { echo "CANNOT RUN: no container engine answers"; exit 3; }
DIR=$(mktemp -d)
trap 'rm -rf "$DIR"' EXIT
BAD=http://127.0.0.1:1/none
RPM="printf '[bad]\nname=bad\nbaseurl=$BAD\nenabled=1\ngpgcheck=0\nskip_if_unavailable=1\n' >/etc/yum.repos.d/bad.repo"
# one <kind> <image> <what adds a source that refuses> [what the image needs first]
one() {
	(
		timeout 240 docker run --rm --memory 900m -v "$PB:/pb:ro" "$2" sh -c "${4:-true}
echo first; /pb scan --refresh --json --no-compliance 2>/dev/null | tr -d '\n'; echo
$3
echo second; /pb scan --refresh --json --no-compliance 2>/dev/null | tr -d '\n'; echo" >"$DIR/$1.$(echo "$2" | tr '/:' '--')" 2>&1
	) &
}
one apt ubuntu:focal-20200115 "echo 'deb [trusted=yes] $BAD x main' >/etc/apt/sources.list.d/bad.list"
one apt debian:12.0 "echo 'deb [trusted=yes] $BAD x main' >/etc/apt/sources.list.d/bad.list"
one apk alpine:3.20.0 "echo $BAD >>/etc/apk/repositories"
wait
one dnf rockylinux:9.0 "$RPM"
one dnf fedora:42 "$RPM"
wait
one yum amazonlinux:2.0.20220121.0 "$RPM"
one zypper opensuse/leap:15.6 "zypper -n ar -G $BAD bad"
one opkg openwrt/rootfs:x86-64-23.05.0 "echo 'src/gz bad $BAD' >>/etc/opkg/customfeeds.conf" "mkdir -p /var/lock"
wait
FAILED=0
for f in "$DIR"/*; do
	name=$(basename "$f")
	kind=${name%%.*}
	python3 -I - "$f" "$kind" "${name#*.}" <<'PY' || FAILED=1
import json, sys
path, kind, image = sys.argv[1:]
lines = open(path, errors="replace").read().split("\n")
good = True
def check(what, ok, got):
    global good
    good = good and ok
    print(("  ok    " if ok else "  FAIL  ") + image + ": " + what + ("" if ok else ": got " + str(got)[:300]))
def after(word):
    try:
        return json.loads(lines[lines.index(word) + 1])
    except (ValueError, IndexError):
        return None
first, second = after("first"), after("second")
if first is None or second is None:
    check("both scans end with a report", False, lines[-6:])
    sys.exit(1)
check(kind + " is among what was scanned", kind in first["providers"], first["providers"])
check("with every source answering, nothing is said of " + kind, kind not in first.get("errors", {}), first.get("errors"))
said = second.get("errors", {}).get(kind, "")
check("with one source away, it says " + kind + " could not be refreshed", "could not be refreshed" in said, said or "nothing")
sys.exit(0 if good else 1)
PY
done
[ $FAILED = 0 ] && echo "all passed" || { echo "FAILED"; exit 1; }
