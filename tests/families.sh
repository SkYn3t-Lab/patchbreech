#!/bin/sh
# End-to-end test of the update types for the Linux families: on each one a
# real agent finds real pending updates and installs one from the portal.
#
#   sh tests/families.sh /path/to/patchbreech [family...]
#
# Each "machine" is a container from an old image of that family, sharing
# the host's network only so that it can reach the portal on a loopback
# port. The binary must be statically linked (CGO_ENABLED=0), because it is
# run as it is inside every one of them. Each container may use at most a
# gigabyte of memory, so that a large upgrade cannot starve the machine the
# test runs on. Everything is removed at the end.
# Families: dnf dnf5 zypper apk opkg pacman. The pacman run upgrades a whole
# Arch system, a few hundred megabytes, so it comes last.
# More systems, each named for itself and run only when asked for, share a
# package manager with one of those: debian12 alma9 alma8 rocky8 fedora40
# leap155 alpine318 alpine319 alpine321 openwrt2203 openwrt2410 openwrt2512
# rhel9 rhel8 centos9
# oracle9 oracle8 amazon2023 mageia9 sles155 tumbleweed debian11
# debian13 ubuntu2004 ubuntu2204 manjaro amazon2.
set -u
PB=$(readlink -f "${1:?usage: families.sh /path/to/patchbreech [family...]}")
. "$(dirname "$0")/database.sh"
pb_database
shift
[ $# -gt 0 ] || set -- dnf dnf5 zypper apk opkg pacman
PORT=${PORTAL_TEST_PORT:-18491}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
PID=""
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
stop() {
	docker rm -f pbtest-family >/dev/null 2>&1
	[ -n "$PID" ] && kill "$PID" 2>/dev/null
	PID=""
}
finish() {
	stop
	pb_databases_drop
	rm -rf "$DIR"
}
trap finish EXIT
page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
# await job-path state seconds
await() {
	n=0
	while [ $n -lt "$3" ]; do
		if page "$1" | grep -q "<span class=\"label [a-z]*\">$2</span>"; then return 0; fi
		sleep 3
		n=$((n + 3))
	done
	return 1
}
inside() { docker exec pbtest-family sh -c "$1" 2>/dev/null; }

# family: name, image, update type, what to run before the agent starts,
# and how to ask the machine which version of a package it has.
family() {
	name=$1 image=$2 type=$3 prepare=$4 version=$5
	echo "$name ($image)"
	docker pull -q "$image" >/dev/null || { check "the image is available" no yes; return; }
	rm -rf "$DIR/data"
	pb_database # each family's portal starts from nothing
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
		sleep 0.3
	done
	curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
	CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
	TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
	docker run -d --name pbtest-family --network host --memory 1g --memory-swap 1g -e LC_ALL=C -v "$PB":/patchbreech:ro "$image" \
		sh -c "$prepare; echo $TOKEN >/enroll-token; exec /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2" >/dev/null
	n=0
	DEV=""
	while [ -z "$DEV" ] && [ $n -lt 300 ]; do
		DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
		sleep 2
		n=$((n + 2))
	done
	check "the machine is listed" "${#DEV}" 12

	JOB=$(post "/devices/$DEV/act" -d do=check)
	# The agent may be in its first scan still, and takes no work until that
	# is done: it allows a refresh of the lists fifteen minutes, and a mirror
	# of an old release can be that slow. So this waits as long.
	await "$JOB" done 900
	refreshed=$?
	check "the lists were refreshed and the machine checked" "$refreshed" 0
	if [ "$refreshed" -ne 0 ]; then
		# Why: how the job stands, what it wrote, and the agent's last words.
		echo "        the job stands at: $(page "$JOB" | sed -n 's/.*<span class="label [a-z]*">\([^<]*\)<\/span>.*/\1/p' | sort -u | tr '\n' ' ')"
		page "$JOB" | sed -e 's/<[^>]*>//g' -e 's/^[ \t]*//' | grep -i -E 'error|fail|could not|cannot|timed out|refus' | head -8 | cut -c1-300 | sed 's/^/        the job says: /'
		docker logs pbtest-family 2>&1 | tail -6 | cut -c1-300 | sed 's/^/        the agent says: /'
	fi
	case $image in
	openwrt/*)
		# The image is an early release of its series, and OpenWrt has released
		# since: the machine fetches OpenWrt's list of releases and says so.
		check "the machine says that a newer release of OpenWrt exists, and that it is not installed from here" "$([ "$(page "/devices/$DEV" | grep -c 'a release of OpenWrt is \(installed by writing\|written over\)')" -ge 1 ] && echo yes)" yes
		;;
	esac
	ITEM=$(page "/devices/$DEV" | sed -n "s/.*name=\"item\" value=\"$type|\([^\"]*\)\".*/\1/p" | head -1)
	check "updates of this type were found" "$([ -n "$ITEM" ] && echo yes)" yes
	[ -n "$ITEM" ] || { stop; return; }
	if [ "$type" = yum ]; then
		# Amazon Linux 2: an image this old waits for fixes its publisher
		# numbered and rated, and yum is asked for both.
		vl=$(page "/vulnerabilities?device=$DEV")
		check "yum says which vulnerabilities its updates fix" "$([ "$(echo "$vl" | grep -o 'CVERecord?id=CVE-' | wc -l)" -ge 1 ] && echo yes)" yes
		check "and how its publisher rated them" "$([ "$(echo "$vl" | grep -o 'rated-critical\|rated-important\|rated-moderate\|rated-low' | wc -l)" -ge 1 ] && echo yes)" yes
	fi
	# The names this family's own programs give: every update the machine
	# reported is for a package it reported as installed, and the page of
	# its packages offers the one above with a tick or says why not.
	pk=$(page "/inventory/software?device=$DEV&pending=1")
	waiting=$(echo "$pk" | sed -n 's/.*with an update waiting <span class="count">\([0-9]*\)<.*/\1/p' | head -1)
	check "the machine's packages say which have an update waiting" "$([ "${waiting:-0}" -ge 1 ] && echo yes)" yes
	case $image in
	# The newer release of OpenWrt is an update of the system itself and no
	# package, so the page sets that one apart, and only that one.
	openwrt/*) check "and the one update that is for no package in the list is the release of OpenWrt itself" "$(echo "$pk" | grep -c '\. 1 more update is for something that is not a package')" 1 ;;
	*) check "and no update of it is for something the list of packages does not have" "$(echo "$pk" | grep -c 'for something that is not a package')" 0 ;;
	esac
	check "the update found above is among them, by the name it is installed under" "$(echo "$pk" | grep -c -F "value=\"$type|$ITEM\"")" 1
	before=$(inside "$version ${ITEM%.*}")
	[ -n "$before" ] || before=$(inside "$version $ITEM")

	if [ "$type" = pacman ]; then
		JOB=$(post /jobs -d "title=One package" -d "device=$DEV" -d mode=match -d "match=$ITEM" -d when=now -d reboot=never)
		await "$JOB" failed 120
		check "one package alone is refused" "$(page "$JOB" | grep -c 'only whole-system upgrades')" 1
		check "and nothing was installed" "$(inside "$version $ITEM")" "$before"
		JOB=$(post /jobs -d "title=Everything" -d "device=$DEV" -d mode=all -d when=now -d reboot=never)
		await "$JOB" done 600
		check "the whole system was upgraded" "$?" 0
		check "nothing is pending afterward" "$(page "/devices/$DEV" | grep -c "name=\"item\" value=\"$type|")" 0
	else
		JOB=$(post /jobs -d "title=One package" -d "device=$DEV" -d mode=match -d "match=$ITEM" -d when=now -d reboot=never)
		await "$JOB" done 240
		finished=$?
		check "the job finished" "$finished" 0
		if [ "$finished" -ne 0 ]; then
			# Why: how the job stands, what its page says, and the agent's last words.
			echo "        the job stands at: $(page "$JOB" | sed -n 's/.*<span class="label [a-z]*">\([^<]*\)<\/span>.*/\1/p' | sort -u | tr '\n' ' ')"
			page "$JOB" | sed -e 's/<[^>]*>//g' -e 's/^[ \t]*//' | grep -v '^$' | tail -25 | cut -c1-300 | sed 's/^/        the job says: /'
			docker logs pbtest-family 2>&1 | tail -8 | cut -c1-300 | sed 's/^/        the agent says: /'
		fi
		check "the run records it as installed" "$([ "$(page "$JOB" | grep -c '<span class="label ok">installed</span>')" -ge 1 ] && echo yes)" yes
		check "it is no longer pending" "$(page "/devices/$DEV" | grep -c "name=\"item\" value=\"$type|$ITEM\"")" 0
	fi
	after=$(inside "$version ${ITEM%.*}")
	[ -n "$after" ] || after=$(inside "$version $ITEM")
	check "the package really changed version ($ITEM)" "$([ -n "$before" ] && [ "$before" != "$after" ] && echo changed)" changed
	stop
}

for f in "$@"; do
	case $f in
	dnf) family dnf rockylinux:9.0 dnf true "rpm -q" ;;
	dnf5) family dnf5 fedora:42 dnf true "rpm -q" ;;
	# The image is current, so one package is first put back to the version
	# the release shipped with.
	zypper) family zypper opensuse/leap:15.6 zypper "zypper -n -q refresh; zypper -n -q --no-refresh in --oldpackage --from repo-oss xz >/dev/null 2>&1" "rpm -q" ;;
	apk) family apk alpine:3.20.0 apk true "apk list -I" ;;
	# The image ships without the machine's own signing key, which an
	# installed system has, so it is made first.
	pacman) family pacman archlinux:base-20250105.0.295102 pacman "pacman-key --init >/dev/null 2>&1; pacman-key --populate archlinux >/dev/null 2>&1" "pacman -Q" ;;
	opkg) family opkg openwrt/rootfs:x86-64-23.05.0 opkg "mkdir -p /var/lock /var/run" "opkg list-installed" ;;
	# The same package managers on other systems and releases.
	debian12) family "Debian 12" debian:12.0 apt true "dpkg-query -W" ;;
	alma9) family "AlmaLinux 9" almalinux:9.0 dnf true "rpm -q" ;;
	# AlmaLinux signs its 8 packages with a key newer than this image has; a
	# machine installed from it is given the key first, as its publisher says.
	alma8) family "AlmaLinux 8" almalinux:8.6 dnf "rpm --import https://repo.almalinux.org/almalinux/RPM-GPG-KEY-AlmaLinux >/dev/null 2>&1" "rpm -q" ;;
	rocky8) family "Rocky Linux 8" rockylinux:8.5 dnf true "rpm -q" ;;
	fedora40) family "Fedora 40" fedora:40 dnf true "rpm -q" ;;
	leap155) family "openSUSE Leap 15.5" opensuse/leap:15.5 zypper "zypper -n -q refresh; zypper -n -q --no-refresh in --oldpackage --from repo-oss xz >/dev/null 2>&1" "rpm -q" ;;
	alpine318) family "Alpine 3.18" alpine:3.18.0 apk true "apk list -I" ;;
	alpine319) family "Alpine 3.19" alpine:3.19.0 apk true "apk list -I" ;;
	alpine321) family "Alpine 3.21" alpine:3.21.0 apk true "apk list -I" ;;
	openwrt2203) family "OpenWrt 22.03" openwrt/rootfs:x86-64-22.03.0 opkg "mkdir -p /var/lock /var/run" "opkg list-installed" ;;
	openwrt2410) family "OpenWrt 24.10" openwrt/rootfs:x86-64-24.10.1 opkg "mkdir -p /var/lock /var/run" "opkg list-installed" ;;
	# From 25.12 OpenWrt's package manager is apk.
	openwrt2512) family "OpenWrt 25.12" openwrt/rootfs:x86-64-25.12.0 apk "mkdir -p /var/lock /var/run" "apk list -I" ;;
	# Red Hat's own packages and repositories, as its universal base image
	# carries them: the same userland as an installed system, with the
	# repositories anybody may use.
	rhel9) family "Red Hat Enterprise Linux 9" redhat/ubi9:9.0.0 dnf true "rpm -q" ;;
	rhel8) family "Red Hat Enterprise Linux 8" redhat/ubi8:8.6 dnf true "rpm -q" ;;
	centos9) family "CentOS Stream 9" quay.io/centos/centos:stream9-development dnf true "rpm -q" ;;
	oracle9) family "Oracle Linux 9" oraclelinux:9 dnf true "rpm -q" ;;
	oracle8) family "Oracle Linux 8" oraclelinux:8.5 dnf true "rpm -q" ;;
	amazon2023) family "Amazon Linux 2023" amazonlinux:2023.0.20230315.0 dnf true "rpm -q" ;;
	mageia9) family "Mageia 9" mageia:9 dnf true "rpm -q" ;;
	# SUSE's own packages, as its base container image carries them.
	sles155) family "SUSE Linux Enterprise 15 SP5" registry.suse.com/bci/bci-base:15.5 zypper true "rpm -q" ;;
	tumbleweed) family "openSUSE Tumbleweed" opensuse/tumbleweed:latest zypper true "rpm -q" ;;
	debian11) family "Debian 11" debian:11.0 apt true "dpkg-query -W" ;;
	debian13) family "Debian 13" debian:13.0 apt true "dpkg-query -W" ;;
	ubuntu2004) family "Ubuntu 20.04" ubuntu:focal-20200115 apt true "dpkg-query -W" ;;
	ubuntu2204) family "Ubuntu 22.04" ubuntu:jammy-20220130 apt true "dpkg-query -W" ;;
	manjaro) family "Manjaro" manjarolinux/base:latest pacman "pacman-key --init >/dev/null 2>&1; pacman-key --populate archlinux manjaro >/dev/null 2>&1" "pacman -Q" ;;
	# From before dnf: yum.
	amazon2) family "Amazon Linux 2" amazonlinux:2.0.20220121.0 yum true "rpm -q" ;;
	*) echo "unknown family: $f" && fails=$((fails + 1)) ;;
	esac
done

echo
[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
