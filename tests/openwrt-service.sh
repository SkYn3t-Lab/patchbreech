#!/bin/sh
# End-to-end test of the agent as a service of an OpenWrt device: a router that
# is emulated on this machine (tests/router.sh), with a portal beside it.
#
#   sh tests/openwrt-service.sh /path/to/patchbreech [release]
#
# It checks that "patchbreech install agent" on the router:
#
#   1. enrolls it and makes a service that runs and starts with the device
#   2. has it started again after it is killed
#   3. has it back after a restart as the same device, though all of /var is
#      in memory there and gone
#   4. has it back as the same device after an image was written over the
#      system: the settings come through whole and small, nothing is added to
#      the owner's own list of what to keep, and the program is fetched anew
#   5. leaves no service and no list behind after "uninstall"
#
# Needs the internet, qemu-system-x86_64, python3, curl, openssl and about 400 MB, and
# takes about ten minutes. Installs nothing here.
set -u
PB=$(readlink -f "${1:?usage: openwrt-service.sh /path/to/patchbreech [release]}")
FROM=${2:-24.10.8}
. "$(dirname "$0")/database.sh"
PORT=${OPENWRT_TEST_PORT:-18785}
FAR=$((PORT + 1))
URL=https://127.0.0.1:$PORT
# Where QEMU shows this machine's own address to the router.
SEEN=https://10.0.2.2:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0 PID="" VM=""

cannot() { echo "CANNOT RUN: $1"; exit 3; }
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
command -v qemu-system-x86_64 >/dev/null || cannot "there is no qemu-system-x86_64 here"
pb_database

finish() {
	trap - EXIT
	[ $fails = 0 ] || { echo "== the portal"; tail -8 "$DIR/portal.log" | cut -c1-300; echo "== the router"; router 'logread | grep -i patchbreech | tail -12; ls -la /etc/patchbreech /lib/upgrade/keep.d/patchbreech*' | cut -c1-400; tail -c 800 "$DIR/console"; }
	kill $PID $VM 2>/dev/null
	pb_databases_drop
	ssh-keygen -R "[127.0.0.1]:$FAR" >/dev/null 2>&1
	rm -rf "$DIR"
	[ $fails = 0 ] && echo "PASS" || echo "FAILED: $fails"
	[ $fails = 0 ] || exit 1
}
page() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
router() { timeout 150 ssh -n -i "$DIR/key" -p $FAR -o BatchMode=yes -o ConnectTimeout=8 -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="$DIR/known" root@127.0.0.1 "$@" 2>/dev/null; }
runs() { router cat /etc/openwrt_release | sed -n "s/^DISTRIB_RELEASE='\(.*\)'/\1/p"; }
send() { ssh -i "$DIR/key" -p $FAR -o BatchMode=yes -o ConnectTimeout=8 -o UserKnownHostsFile="$DIR/known" root@127.0.0.1 "cat >$2" <"$1" 2>/dev/null; }

. "$(dirname "$0")/router.sh"

# An agent asks for https of a portal that is not on its own machine.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj /CN=portal -addext "subjectAltName=IP:127.0.0.1,IP:10.0.2.2" -keyout "$DIR/tls.key" -out "$DIR/tls.pem" 2>/dev/null || cannot "openssl made no certificate"
export CURL_CA_BUNDLE="$DIR/tls.pem"
mkdir "$DIR/programs"
ln -s "$PB" "$DIR/programs/patchbreech-linux-amd64"
"$PB" portal --listen 127.0.0.1:$PORT --programs "$DIR/programs" --tls-cert "$DIR/tls.pem" --tls-key "$DIR/tls.key" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.5
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"

SERVICE=/etc/init.d/patchbreech-agent
devices() { page / | grep -o 'href="/devices/[0-9a-f]*">[^<]*<' | sort -u | sed 's/.*devices\///; s/">/ /; s/<//'; }
pid() { router "pidof patchbreech"; }
# What shows that the device is heard: a job for it that finds nothing to do
# ends, which it does only when that device answers. It ends as failed when
# OpenWrt's package lists could not be fetched, and then its words are shown.
answers() { # most seconds
	at=$(curl -s --max-time 20 -b "$JAR" -o /dev/null -D - --data-urlencode "csrf=$CSRF" -d "title=Are you there" -d "device=${WHO%% *}" -d mode=match -d match=no-package-of-this-name -d when=now -d reboot=never $URL/jobs | tr -d '\r' | sed -n 's/^[Ll]ocation: //p')
	[ -n "$at" ] || { echo "no job was made"; return; }
	n=0
	while [ $n -lt "$1" ]; do
		sleep 5
		n=$((n + 5))
		page "$at" >"$DIR/answer"
		grep -q '<span class="label [a-z]*">done</span>' "$DIR/answer" && { echo yes; return; }
		grep -q '<span class="label [a-z]*">failed</span>' "$DIR/answer" && {
			sed 's/<[^>]*>/ /g' "$DIR/answer" | tr -s ' \n' ' ' | grep -o 'could not .\{0,300\}' | head -2 | sed 's/^/        it answers, and its job says: /' >&2
			echo yes
			return
		}
	done
	echo "not within $1 s"
}

echo "1. installed"
send "$PB" /tmp/patchbreech
send "$DIR/enroll" /tmp/enroll
router 'mkdir -p /etc/patchbreech'
send "$DIR/tls.pem" /etc/patchbreech/ca.pem
router "chmod +x /tmp/patchbreech; /tmp/patchbreech install agent --portal $SEEN --ca /etc/patchbreech/ca.pem --enroll-file /tmp/enroll --poll 2; echo ended \$?; rm -f /tmp/patchbreech /tmp/enroll" >"$DIR/said"
check "the install ends well" "$(tail -1 "$DIR/said")" "ended 0"
[ "$(tail -1 "$DIR/said")" = "ended 0" ] || { cut -c1-300 "$DIR/said" | tail -5; }
check "it is a service that starts with the device" "$(router "$SERVICE enabled && echo yes")" yes
sleep 3
first=$(pid)
check "it runs" "$([ -n "$first" ] && echo yes)" yes
# What the agent holds open must not keep the service from its own commands.
check "a command to the service answers while it runs" "$(router "$SERVICE restart && $SERVICE status")" running
sleep 3
after=$(pid)
check "that restarted it" "$([ -n "$after" ] && [ "$after" != "$first" ] && echo yes)" yes
first=$after
WHO=$(devices)
check "the portal knows it by its name" "${WHO#* }" pretend-router
[ $fails = 0 ] || exit 1
check "it does what the portal asks" "$(answers 180)" yes
[ $fails = 0 ] || exit 1

echo "2. killed"
router "kill -9 $first"
sleep 16
check "it was started again" "$([ -n "$(pid)" ] && [ "$(pid)" != "$first" ] && echo yes)" yes

echo "3. the router restarts"
router 'sleep 2; reboot' &
sleep 20
check "it is back and answers" "$(answers 300)" yes
check "as the same device, and there is one" "$(devices)" "$WHO"

echo "4. an image is written over the system"
check "the owner's own list of what to keep was left alone" "$(router 'grep -c patchbreech /etc/sysupgrade.conf')" 0
router 'uci set system.@system[0].notes=mine; uci commit system; sync'
send "$DIR/$IMG.gz" /tmp/again.img.gz
router 'sysupgrade -b /tmp/kept.tar.gz'
check "the settings that are carried over stay small" "$(router '[ $(wc -c </tmp/kept.tar.gz) -lt 200000 ] && echo yes')" yes
router 'sysupgrade /tmp/again.img.gz >/tmp/said 2>&1' &
sleep 45
check "it is back and answers" "$(answers 300)" yes
check "the owner's settings came through" "$(router 'uci -q get system.@system[0].notes')" mine
check "it fetched its program from the portal" "$(router 'logread | grep -c "Fetching it from"')" 1
check "the system was written anew" "$(router 'command -v tree')" ""
check "as the same device, and there is one" "$(devices)" "$WHO"
check "it still starts with the device" "$(router "$SERVICE enabled && echo yes")" yes

echo "5. uninstalled"
router "/usr/bin/patchbreech uninstall agent" >/dev/null
sleep 3
check "nothing of it runs" "$(pid)" ""
check "no service and no list are left" "$(router "ls $SERVICE /etc/rc.d/*patchbreech* /lib/upgrade/keep.d/patchbreech*")" ""
exit 0
