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
#   2. a job that may not restart the router changes nothing
#   3. one that may installs the newest of its own series: the router comes
#      back with its settings and a package somebody had added, and a copy
#      of the settings lies beside the agent, for its account alone
#   4. the same for the step to the next series, whose package manager is
#      another one
#
# The packages with a newer version are updated first, by the job that leaves
# the release alone. Begun with 25.12.0, that is apk over SSH, and the step
# to the next series is left out.
#
# OpenWrt's server builds the images, so this needs the internet, and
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
runs() { router cat /etc/openwrt_release | sed -n "s/^DISTRIB_RELEASE='\(.*\)'/\1/p"; }

IMG=openwrt-$FROM-x86-64-generic-ext4-combined.img
AT=https://downloads.openwrt.org/releases/$FROM/targets/x86/64
curl -fsS --max-time 300 -o "$DIR/$IMG.gz" "$AT/$IMG.gz" || cannot "the image of OpenWrt $FROM could not be fetched"
want=$(curl -fsS --max-time 60 "$AT/sha256sums" | sed -n "s/^\([0-9a-f]*\) \*$IMG.gz$/\1/p")
[ -n "$want" ] && [ "$(sha256sum "$DIR/$IMG.gz" | cut -d' ' -f1)" = "$want" ] || cannot "the image does not have the sum OpenWrt published"
# gzip says that something follows the image, which is OpenWrt's signature.
gunzip -q "$DIR/$IMG.gz" 2>/dev/null
[ -s "$DIR/$IMG" ] || cannot "the image could not be unpacked"
ssh-keygen -q -t ed25519 -N '' -f "$DIR/key"

qemu-system-x86_64 -m 512 -smp 2 -display none -monitor none \
	-serial "unix:$DIR/serial,server=on,wait=off" \
	-drive "file=$DIR/$IMG,format=raw,if=virtio" \
	-netdev "user,id=lan,net=192.0.2.0/24,restrict=on,hostfwd=tcp:127.0.0.1:$FAR-192.0.2.1:22" -device virtio-net-pci,netdev=lan \
	-netdev user,id=wan -device virtio-net-pci,netdev=wan >"$DIR/qemu.log" 2>&1 &
VM=$!
trap finish EXIT
: >"$DIR/console"
# The console of a fresh OpenWrt is open to whoever is in front of it: the
# key goes in there, as a person with a cable would do it.
cat >"$DIR/console.py" <<'EOF'
import socket, sys, time
at, key, log = sys.argv[1:]
s = socket.socket(socket.AF_UNIX)
for _ in range(100):
    try:
        s.connect(at)
        break
    except OSError:  # QEMU has not made it yet
        time.sleep(0.2)
s.settimeout(1)
seen, sent, began = b"", False, time.time()
with open(log, "ab", 0) as out:
    while True:
        try:
            got = s.recv(4096)
            if not got:
                break
            out.write(got)
            seen = (seen + got)[-4000:]
        except socket.timeout:
            if not sent:
                s.sendall(b"\n")
        if not sent and b"root@" in seen and b"# " in seen and time.time() - began > 5:
            sent = True
            s.sendall(b"echo '" + open(key, "rb").read().strip() + b"' >/etc/dropbear/authorized_keys; chmod 600 /etc/dropbear/authorized_keys\n")
            time.sleep(1)
            # An address of its own, so that what survives the upgrade is not
            # what every new router starts with.
            s.sendall(b"uci -q delete network.lan.ipaddr; uci set network.lan.ipaddr=192.0.2.1; uci set network.lan.netmask=255.255.255.0; uci commit network; /etc/init.d/network restart\n")
EOF
python3 -I "$DIR/console.py" "$DIR/serial" "$DIR/key.pub" "$DIR/console" &
CONSOLE=$!
VM="$VM $CONSOLE"
n=0
until [ "$(runs)" = "$FROM" ] || [ $n -ge 60 ]; do sleep 5; n=$((n + 1)); done
check "the router runs $FROM" "$(runs)" "$FROM"
[ $fails = 0 ] || exit 1
n=0
until router ping -c1 -W3 downloads.openwrt.org >/dev/null || router uclient-fetch -q -T 10 -O /dev/null https://downloads.openwrt.org/.versions.json || [ $n -ge 20 ]; do sleep 5; n=$((n + 1)); done
router "uci set system.@system[0].hostname=pretend-router; uci commit system; echo pretend-router >/proc/sys/kernel/hostname; if command -v apk >/dev/null; then apk update >/dev/null && apk add tree >/dev/null; else opkg update >/dev/null && opkg install tree >/dev/null; fi"
check "somebody's package is on it" "$(router 'command -v tree')" /usr/sbin/tree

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
	check "the router was not touched" "$(runs) $(router 'ls /tmp/patchbreech-openwrt.bin 2>/dev/null')" "$step "
	echo "3. a job that may, from $step to $to"
	began=$(date +%s)
	run=$(post /jobs "title=Upgrade" "device=$DEV" mode=all provider=openwrt when=now reboot=if-required)
	check "the job is done" "$(settle "$run" 2400)" "done"
	echo "        after $(($(date +%s) - began)) s"
	check "the router runs $to" "$(runs)" "$to"
	check "the run records it as installed" "$(words "$run" | grep -c "openwrt $step $to installed")" 1
	check "its name is what it was" "$(router uci get system.@system[0].hostname)" pretend-router
	check "the package somebody had added is there" "$(router 'command -v tree')" /usr/sbin/tree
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
