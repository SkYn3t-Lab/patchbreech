#!/bin/sh
# End-to-end test of what is out of date inside the images of running
# containers, on real images from Docker Hub.
#
#   sh tests/inside-updates.sh /path/to/patchbreech
#
# Needs python3. Starts a container each of old images of four systems, one
# with no dnf in it and one with no network, scans this machine, and compares what the scan says
# of each with what the image's own package manager says when a person asks
# it by hand. Nothing may have been written in the running ones, and nothing
# the scan made may be left. Takes several minutes: every list is fetched.
set -u
PB=${1:?usage: inside-updates.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pblate-$$
NET=$PRE-net
fails=0
ALL="alpine debian rocky suse small"

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	for c in $ALL alone cut; do docker rm -f "$PRE-$c" >/dev/null 2>&1; done
	docker network rm "$NET" >/dev/null 2>&1
	rm -rf "$DIR"
}
image() {
	case $1 in
	alpine) echo alpine:3.20.0 ;;
	cut) echo alpine:3.19.0 ;;
	debian | alone) echo debian:bookworm-20240110-slim ;;
	rocky) echo rockylinux:9.3 ;;
	small) echo rockylinux:9.3-minimal ;;
	suse) echo opensuse/leap:15.6 ;;
	esac
}
# byhand prints how many packages the image's own system has newer.
byhand() {
	case $1 in
	alpine) set -- "$1" 'apk update >/dev/null && apk list -u 2>/dev/null | grep -c "upgradable from"' ;;
	debian) set -- "$1" 'apt-get update >/dev/null 2>&1; apt-get -s dist-upgrade | grep -c "^Inst [^ ]* \["' ;;
	rocky) set -- "$1" 'dnf -q check-update 2>/dev/null | sed "/^Obsoleting/,\$d" | grep -c "^[^ ]*\.[a-z0-9_]* "' ;;
	suse) set -- "$1" 'zypper -q refresh >/dev/null 2>&1; zypper -q list-updates | grep -c "^v "' ;;
	esac
	docker run --rm --network "$NET" --entrypoint sh "$(image "$1")" -c "$2"
}
said() { # container, expression over c
	python3 -I -c 'import json, sys
r = json.load(open(sys.argv[1]))
c = [c for c in r["inside"]["containers"] if c["name"] == sys.argv[2]][0]
print(eval(sys.argv[3]))' "$DIR/scan.json" "$PRE-$1" "$2"
}

if ! docker info >/dev/null 2>&1; then
	echo "CANNOT RUN: this test starts containers, and no container engine answers this account on this machine"
	exit 3
fi
trap finish EXIT
for c in $ALL cut; do
	(docker image inspect "$(image $c)" >/dev/null 2>&1 || docker pull -q "$(image $c)" >/dev/null 2>&1 || touch "$DIR/$c.missing") &
done
wait
for c in $ALL cut; do
	if [ -e "$DIR/$c.missing" ]; then
		echo "CANNOT RUN: the image $(image $c) could not be pulled"
		exit 3
	fi
done
docker network create "$NET" >/dev/null
for c in $ALL; do
	docker run -d --name "$PRE-$c" --network "$NET" --entrypoint sh "$(image $c)" -c 'sleep 3000' >/dev/null
done
# Two with no network: one of an image that another container runs from, by
# name before that one, and one of an image of its own.
for c in alone cut; do docker run -d --name "$PRE-$c" --network none "$(image $c)" sleep 3000 >/dev/null; done
for c in $ALL; do docker diff "$PRE-$c" | sort >"$DIR/$c.before"; done
volumes=$(docker volume ls -q | wc -l)

echo "1. a scan"
start=$(date +%s)
for c in alpine debian rocky suse; do byhand $c >"$DIR/$c.byhand" & done
"$PB" scan --json >"$DIR/scan.json" 2>"$DIR/scan.err"
echo "        it took $(($(date +%s) - start)) seconds"
wait
for c in $ALL; do
	if [ "$c" = small ]; then continue; fi
	n=$(cat "$DIR/$c.byhand")
	check "$c: as many as its own package manager says" "$(said $c 'len(c.get("late", []))')" "$n"
	# openSUSE's last image can hold everything its repositories have.
	[ $c = suse ] || check "$c: and that is more than none" "$([ "$n" -gt 0 ] && echo yes)" yes
done
check "one with no dnf in it says that it cannot be asked, or how many" "$(said small 'bool(c.get("late") or c.get("late_note"))')" True
echo "        small: $(said small 'c.get("late_note") or len(c["late"])')"
check "each names the version it would get" "$(said debian 'all(u["current"] and u["target"] for u in c["late"])')" True
check "and Debian's security updates are marked" "$(said debian 'any(u.get("security") for u in c["late"])')" True
check "one with no network has what its image says elsewhere" "$(said alone 'len(c.get("late", []))')" "$(cat "$DIR/debian.byhand")"
check "one whose image is asked nowhere else says so, and not that nothing is out of date" "$(said cut '"late" not in c and "could not be fetched" in c["late_note"]')" True

echo "2. nothing is left"
for c in $ALL; do
	docker diff "$PRE-$c" | sort >"$DIR/$c.after"
	check "$c: nothing was written in the running container" "$(cmp "$DIR/$c.before" "$DIR/$c.after" && echo same)" same
done
check "no container made to ask is left" "$(docker ps -aq --filter label=patchbreech.look | wc -l)" 0
check "nor a volume" "$(docker volume ls -q | wc -l)" "$volumes"

echo "3. turned off"
"$PB" scan --json --no-inside-updates >"$DIR/scan.json" 2>/dev/null
check "nothing is asked" "$(said alpine '"late" not in c and "late_at" not in c and len(c["packages"]) > 0')" True

echo
if [ "$fails" -gt 0 ]; then for c in $ALL alone cut; do echo "        $c: $(said $c 'c.get("late_note")')"; done; echo "$fails FAILED"; exit 1; fi
echo "all passed"
