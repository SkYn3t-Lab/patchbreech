#!/bin/sh
# What was put on a machine by hand is found, and what a package owns is not.
#
#   sh tests/loose.sh <patchbreech for linux/amd64>
#
# A scan lists, as software of the kind "file", whatever stands in
# /usr/local/bin, /usr/local/sbin or /opt and belongs to no package. In a
# throwaway container of each system this puts there: a program made by
# hand, a daemon made by hand, a link to the program, a link to a file a
# package owns (by the name the shell finds it under, which is not always
# the name the package manager knows it by), a link into /opt, a folder,
# and in /opt a folder with a file in it and an empty one. The scan must
# then name the five that are nobody's, with the day the program was
# changed, and nothing else beyond what a scan of the image named before
# any of it was put there, which some images have. Where /usr/local/sbin is
# a link to /usr/local/bin, the daemon is named once, where it is.
#
# It needs Docker and python3, no network, and changes nothing outside the
# containers. All of them run side by side.
PB=$(readlink -f "${1:?usage: loose.sh <patchbreech for linux/amd64>}")
docker info >/dev/null 2>&1 || { echo "CANNOT RUN: no container engine answers"; exit 3; }
DIR=$(mktemp -d)
trap 'rm -rf "$DIR"' EXIT
fails=0
PUT='mkdir -p /usr/local/bin /usr/local/sbin /opt/handmade/bin /opt/empty /usr/local/bin/a-folder
printf "#!/bin/sh\n" >/usr/local/bin/handmade; chmod +x /usr/local/bin/handmade; touch -t 202503021200 /usr/local/bin/handmade
printf "#!/bin/sh\n" >/usr/local/sbin/handmade-daemon
: >/opt/handmade/bin/run
ln -s "$(command -v ls)" /usr/local/bin/linked-to-a-package
ln -s /opt/handmade/bin/run /usr/local/bin/linked-into-opt
ln -s /usr/local/bin/handmade /usr/local/bin/linked-to-handmade'
# one <image> [what the image needs first]: a scan of the image as it is,
# a scan with all of that put there, and whether sbin is bin.
one() {
	(
		timeout 240 docker run --rm --network none --memory 900m -v "$PB:/pb:ro" "$1" sh -c "${2:-true}
/pb scan --json --no-compliance 2>/dev/null | tr -d '\n'; echo
$PUT
/pb scan --json --no-compliance 2>/dev/null | tr -d '\n'; echo
[ -L /usr/local/sbin ] && echo one-folder" >"$DIR/$(echo "$1" | tr '/:' '--')" 2>&1
	) &
}
IMAGES="ubuntu:20.04 ubuntu:24.04 debian:12 alpine:3.20 fedora:42 rockylinux:9 amazonlinux:2 opensuse/leap:15.6 archlinux:latest openwrt/rootfs:x86-64-23.05.0"
for image in $IMAGES; do
	docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image" >/dev/null 2>&1 || { echo "CANNOT RUN: the image $image could not be fetched"; exit 3; }
done
one ubuntu:20.04
one ubuntu:24.04
one debian:12
one alpine:3.20
wait
one fedora:42
one rockylinux:9
one amazonlinux:2
wait
one opensuse/leap:15.6
one archlinux:latest
one openwrt/rootfs:x86-64-23.05.0 "mkdir -p /var/lock"
wait
for image in $IMAGES; do
	said=$(python3 -I -c '
import json, sys
lines = open(sys.argv[1]).read().split("\n")
try:
    before, after = json.loads(lines[0]), json.loads(lines[1])
except Exception as e:
    print("no two reports:", e); sys.exit()
files = lambda r: {s["name"]: s.get("version", "") for s in r.get("software") or [] if s.get("kind") == "file"}
had, has = files(before), files(after)
daemon = "/usr/local/bin/handmade-daemon" if "one-folder" in lines else "/usr/local/sbin/handmade-daemon"
want = sorted(["/opt/empty", "/opt/handmade", "/usr/local/bin/handmade", "/usr/local/bin/linked-to-handmade", daemon])
new = sorted(n for n in has if n not in had)
wrong = []
if new != want:
    wrong.append("it names " + (" ".join(new) or "nothing") + " and should name " + " ".join(want))
if has.get("/usr/local/bin/handmade") != "changed 2025-03-02":
    wrong.append("of the program it says %r, not the day it was changed" % has.get("/usr/local/bin/handmade"))
if [n for n in new if not has[n].startswith("changed 20")]:
    wrong.append("it gives no day for " + " ".join(n for n in new if not has[n].startswith("changed 20")))
if not [s for s in after.get("software") or [] if s.get("kind") != "file"]:
    wrong.append("it lists no package at all")
print("; ".join(wrong) or "ok " + str(len(had)))
' "$DIR/$(echo "$image" | tr '/:' '--')")
	case $said in
	"ok "*) echo "  ok    $image names the five that are nobody's and nothing a package owns (the image had ${said#ok } before)" ;;
	*)
		echo "  FAIL  $image: $said"
		fails=$((fails + 1))
		;;
	esac
done
echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
