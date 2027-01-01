#!/bin/sh
# End-to-end test of a release of OpenWrt being installed: a router that is
# emulated on this machine, looked after over SSH by an agent beside it, and
# a portal that drives it.
#
#   sh tests/openwrt.sh /path/to/patchbreech [release to begin with]
#
# The router is OpenWrt's own image for x86, run by QEMU. Its two network
# cards end in that program: its own network, on which it answers DHCP, is
# nowhere else, and it reaches the internet as any program here does. No
# machine on this machine's network can see it. It checks:
#
#   1. the newer release is listed as an update that can be installed, takes
#      a restart and a person, and is left alone by a job that does not name
#      its kind
#   2. a job that may not restart the router changes nothing, and neither does
#      one on a router that gets its names through a package somebody added
#   3. one that may installs the newest of the series after its own, whose
#      package manager can be another one: the router comes back with its
#      settings and the packages somebody had added, a library that is called
#      something else in the new release among them, and a copy of the settings
#      lies beside the agent, for its account alone
#   4. the same once more, when that is not the stable release yet, as from
#      23.05.6
#
# The packages with a newer version are updated first, by the job that leaves
# the release alone. Begun with 25.12.0, that is apk over SSH.
#
# The images and packages are OpenWrt's own, so this needs the internet, and
# qemu-system-x86_64, python3, curl and about 600 MB. It takes from ten
# minutes to half an hour. Installs nothing here.
set -u
PB=$(readlink -f "${1:?usage: openwrt.sh /path/to/patchbreech [release]}")
FROM=${2:-24.10.5}
. "$(dirname "$0")/database.sh"
PORT=${OPENWRT_TEST_PORT:-18780}
FAR=$((PORT + 1))
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0 AGENT="" PID="" VM=""

cannot() { echo "CANNOT RUN: $1"; exit 3; }
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
command -v qemu-system-x86_64 >/dev/null || cannot "there is no qemu-system-x86_64 here"
pb_database

finish() {
	trap - EXIT
	[ $fails = 0 ] || { echo "== the agent"; tail -25 "$DIR/agent.log" | cut -c1-4000; echo "== the router"; tail -c 1500 "$DIR/console"; }
	kill $AGENT $PID $VM 2>/dev/null
	pb_databases_drop
	ssh-keygen -R "[127.0.0.1]:$FAR" >/dev/null 2>&1
	rm -rf "$DIR"
	[ $fails = 0 ] && echo "PASS" || echo "FAILED: $fails"
	[ $fails = 0 ] || exit 1
	exit 0
}
page() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	for field in "$@"; do
		set -- "$@" --data-urlencode "$field"
		shift
	done
	curl -s --max-time 20 -b "$JAR" -o /dev/null -D - --data-urlencode "csrf=$CSRF" "$@" "$URL$path" | tr -d '\r' | sed -n 's/^[Ll]ocation: //p'
}
settle() { # run's page, most seconds: how it ended
	[ -n "$1" ] || { echo "no job was made"; return; }
	n=0
	while [ $n -lt "$2" ]; do
		now=$(page "$1" | sed -n 's/.*<span class="label [a-z]*">\(done\|failed\|aborted\|timed-out\|refused\)<\/span>.*/\1/p' | head -1)
		[ -n "$now" ] && { echo "$now"; return; }
		sleep 3
		n=$((n + 3))
	done
	echo "still running"
}
words() { page "$1" | sed 's/<[^>]*>/ /g; s/&#39;/'"'"'/g' | tr -s ' \n' ' '; }
router() { ssh -n -i "$DIR/key" -p $FAR -o BatchMode=yes -o ConnectTimeout=8 -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="$DIR/known" root@127.0.0.1 "$@" 2>/dev/null; }
behind() { router "if command -v apk >/dev/null; then apk version -l '<' | grep -c ' < '; else opkg list-upgradable | grep -c .; fi"; }
untouched() { echo "$(runs) $(router 'ls /tmp/patchbreech-openwrt.bin 2>/dev/null')"; }
runs() { router cat /etc/openwrt_release | sed -n "s/^DISTRIB_RELEASE='\(.*\)'/\1/p"; }

. "$(dirname "$0")/router.sh"
# A library is called after its interface's version as well, as libcurl4 is.
LIBRARY=libcurl
library() { router "if command -v apk >/dev/null; then apk info -e $LIBRARY; else opkg status '$LIBRARY*' | grep -c ' installed$'; fi >/dev/null && echo yes"; }
router "if command -v apk >/dev/null; then apk add $LIBRARY; else opkg install $LIBRARY; fi >/dev/null"
check "and a library somebody added" "$(library)" yes
[ $fails = 0 ] || exit 1

"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.5
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"
mkdir -m 700 "$DIR/state"
printf '[{"name": "pretend-router", "ssh": "root@127.0.0.1", "port": %s, "key": "%s", "allow_reboot": true}]\n' $FAR "$DIR/key" >"$DIR/targets.json"
# ssh remembers the router's key for whoever runs this, and the next router
# on this port has another one.
ssh-keygen -R "[127.0.0.1]:$FAR" >/dev/null 2>&1
"$PB" agent --portal $URL --enroll-file "$DIR/enroll" --state "$DIR/state/agent.json" --targets "$DIR/targets.json" --host "$DIR/no-engine" --poll 2 --allow-reboot >"$DIR/agent.log" 2>&1 &
AGENT=$!

device() { page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)">pretend-router<.*/\1/p' | head -1; }
offered() { page "/devices/$DEV" | sed -n 's/.*name="item" value="openwrt|\([^"]*\)".*/\1/p' | head -1; }
pending() { words "/devices/$DEV" | grep -o "openwrt [0-9.]* [0-9.]*" | sed -n "s/^openwrt $1 //p" | head -1; }
upgrade() { # what it runs
	step=$1 to=""
	n=0
	while [ -z "$to" ] && [ $n -lt 60 ]; do sleep 5; to=$(pending "$step"); n=$((n + 1)); done
	check "a newer release than $step is listed" "$([ -n "$to" ] && echo yes)" yes
	echo "        it is $to"
	[ -n "$to" ] || return
	check "it can be ticked" "$(offered)" openwrt
	echo "2. a job that may not restart the router, from $step"
	run=$(post /jobs "title=No restart" "device=$DEV" mode=all provider=openwrt when=now reboot=never)
	check "the job fails" "$(settle "$run" 300)" failed
	check "and says what it needs" "$(words "$run" | grep -c 'only by a job that may restart it')" 1
	check "the router was not touched" "$(untouched)" "$step "
	echo "   a job that may, while the router gets its names through a package somebody added"
	# socat passes them on, as a program for encrypted names would.
	router "if command -v apk >/dev/null; then apk add socat; else opkg install socat; fi >/dev/null; uci set dhcp.@dnsmasq[0].noresolv=1; uci add_list dhcp.@dnsmasq[0].server='127.0.0.1#5053'; uci commit dhcp; (socat UDP4-RECVFROM:5053,bind=127.0.0.1,fork UDP4:10.0.2.3:53 >/dev/null 2>&1 </dev/null &); /etc/init.d/dnsmasq restart"
	n=0
	until router "nslookup downloads.openwrt.org 127.0.0.1" >/dev/null || [ $n -ge 10 ]; do sleep 2; n=$((n + 1)); done
	check "it gets them that way" "$(router "nslookup downloads.openwrt.org 127.0.0.1 >/dev/null && echo yes")" yes
	run=$(post /jobs "title=Names" "device=$DEV" mode=all provider=openwrt when=now reboot=if-required)
	check "the job fails" "$(settle "$run" 600)" failed
	check "and says which package it is" "$(words "$run" | grep -c 'from the package socat, which the official image does not have')" 1
	check "the router was not touched" "$(untouched)" "$step "
	router "killall socat; if command -v apk >/dev/null; then apk del socat; else opkg remove socat; fi >/dev/null; uci delete dhcp.@dnsmasq[0].noresolv; uci delete dhcp.@dnsmasq[0].server; uci commit dhcp; /etc/init.d/dnsmasq restart"
	sleep 3
	echo "3. a job that may, from $step to $to"
	began=$(date +%s)
	run=$(post /jobs "title=Upgrade" "device=$DEV" mode=all provider=openwrt when=now reboot=if-required)
	check "the job is done" "$(settle "$run" 2400)" "done"
	echo "        after $(($(date +%s) - began)) s"
	check "the router runs $to" "$(runs)" "$to"
	check "the run records it as installed" "$(words "$run" | grep -c "openwrt $step $to installed")" 1
	check "its name is what it was" "$(router uci get system.@system[0].hostname)" pretend-router
	check "the package somebody had added is there" "$(router "command -v $ADDED >/dev/null && echo yes")" yes
	check "and the library" "$(library)" yes
	check "and nothing of it is said to be missing" "$(words "$run" | grep -c 'could not be put back\|are not back')" 0
	kept=$(ls "$DIR"/state/openwrt-settings/pretend-router-"$step"-*.tar.gz 2>/dev/null)
	check "a copy of its settings was kept" "$(tar -tzf "$kept" 2>/dev/null | grep -c '^etc/config/system$')" 1
	check "for the agent's account alone" "$(stat -c %a "$kept" "$DIR/state/openwrt-settings" | tr '\n' ' ')" "600 700 "
}

echo "1. what is listed"
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 60 ]; do DEV=$(device); sleep 2; n=$((n + 1)); done
check "the router is a device" "${#DEV}" 12
echo "        $(behind) of its packages have a newer version"
run=$(post /jobs "title=Everything" "device=$DEV" mode=all when=now reboot=if-required)
check "a job for everything is done" "$(settle "$run" 900)" "done"
check "and leaves no package behind" "$(behind)" 0
check "and leaves the release alone" "$(runs)" "$FROM"
upgrade "$FROM"
[ $fails = 0 ] || exit 1
case $(runs) in 24.*) upgrade "$(runs)" ;; esac
