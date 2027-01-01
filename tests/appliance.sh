#!/bin/sh
# End-to-end test of a system that patchbreech looks after over SSH and adds no
# service to: OPNsense, pfSense and TrueNAS. An agent on this machine looks after
# the device, and a job in the portal installs its update and may restart it.
#
#   sh tests/appliance.sh /path/to/patchbreech root@host[:port] KIND NAME [keyfile]
#   sh tests/appliance.sh ./patchbreech root@192.0.2.1 opnsense firmware
#
# KIND and NAME are the update as patchbreech lists it: "opnsense firmware",
# "pfsense system" or "truenas system". A package of any other system does as well,
# such as "pkg expat" on DragonFly BSD. The device is a throwaway one that is
# behind, and it is updated and restarted for real. Without a key file, SSH signs in
# with what this account has. The portal and the agent run here, on a loopback port,
# with a throwaway data directory, and are removed at the end.
set -u
USAGE="usage: appliance.sh /path/to/patchbreech root@host[:port] KIND NAME [keyfile]"
PB=$(readlink -f "${1:?$USAGE}")
DEST=${2:?$USAGE}
KIND=${3:?$USAGE}
NAME=${4:?$USAGE}
KEY=${5:-}
. "$(dirname "$0")/database.sh"
pb_database
SSHPORT=22
case $DEST in
*:*) SSHPORT=${DEST##*:} DEST=${DEST%:*} ;;
esac
PORT=${PORTAL_TEST_PORT:-18482}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	kill ${AGENT:+"$AGENT"} "$PID" 2>/dev/null # dash refuses an empty word and ends neither
	pb_databases_drop
	rm -rf "$DIR"
}
# The shell of the account there may be another than sh, such as csh on OPNsense.
far() { echo "$1" | ssh ${KEY:+-i "$KEY"} -p "$SSHPORT" -o BatchMode=yes -o ConnectTimeout=10 "$DEST" sh -s; }
page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^[Ll]ocation: //p'
}
# settled waits for a run to end and prints how it did.
settled() {
	n=0
	while [ $n -lt 720 ]; do
		s=$(page "$1" | sed -n 's/.*<summary><strong>[^<]*<\/strong> <span class="label [a-z ]*">\([a-z ,-]*\)<\/span>.*/\1/p' | head -1)
		case $s in "" | queued | running | held) ;; *) break ;; esac
		sleep 5
		n=$((n + 1))
	done
	echo "$s"
}
pending() { page "/devices/$DEV" | grep -c "name=\"item\" value=\"$KIND|$NAME\""; }
# up is for how many seconds the device has been up. DragonFly's ps cannot say.
up() {
	far 'case $(uname -s) in
	DragonFly) echo $(($(date +%s) - $(sysctl -n kern.boottime | cut -d" " -f4 | tr -d ,))) ;;
	SunOS) echo $(($(date +%s) - $(kstat -p unix:0:system_misc:boot_time | cut -f2))) ;;
	*) ps -o etimes= -p 1 ;;
	esac' 2>/dev/null | tr -d ' '
}

AGENT=""
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.5
done
[ -n "$(up)" ] || { echo "CANNOT RUN: $DEST does not answer over SSH"; exit 3; }
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"
[ -s "$DIR/enroll" ] || { tail -3 "$DIR/portal.log"; echo "CANNOT RUN: the portal did not start"; exit 3; }
printf '[{"name": "looked-after", "ssh": "%s", "port": %s, "allow_reboot": true%s}]\n' "$DEST" "$SSHPORT" "${KEY:+, \"key\": \"$KEY\"}" >"$DIR/targets.json"
"$PB" agent --portal $URL --enroll-file "$DIR/enroll" --state "$DIR/agent.json" --targets "$DIR/targets.json" --poll 2 --allow-reboot >"$DIR/agent.log" 2>&1 &
AGENT=$!

echo "1. the device is listed, and its update"
DEV=
n=0
while [ -z "$DEV" ] && [ $n -lt 200 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)">looked-after<.*/\1/p' | head -1)
	sleep 3
	n=$((n + 1))
done
[ -n "$DEV" ] || { tail -5 "$DIR/agent.log"; echo "FAILED: the device was never listed"; exit 1; }
check "a check for updates ends well" "$(settled "$(post "/devices/$DEV/act" -d do=check)")" done
check "its update is listed" "$(pending)" 1

echo "2. a job installs it, and may restart the device"
BEFORE=$(up)
BEGAN=$(date +%s)
RUN=$(post /jobs -d "title=Trial" -d "device=$DEV" -d mode=match --data-urlencode "match=$NAME" -d when=now -d reboot=if-required)
check "the job ends well" "$(settled "$RUN")" "done"
AFTER=$(up)
check "the device answers" "$([ -n "$AFTER" ] && echo yes)" yes
[ "${AFTER:-0}" -lt $((BEFORE + $(date +%s) - BEGAN - 10)) ] && echo "        it has restarted" || echo "        it has not restarted"

echo "3. afterward"
check "a check for updates ends well" "$(settled "$(post "/devices/$DEV/act" -d do=check)")" done
check "nothing is left to update" "$(pending)" 0
page "$RUN" | sed 's/<[^>]*>/ /g; s/&#39;/'"'"'/g; s/&#34;/"/g' | tr -s ' \t' ' ' | grep -A3 -m2 "$NAME" | cut -c1-300

[ "$fails" -eq 0 ] && echo "PASS" || { tail -25 "$DIR/agent.log" | cut -c1-400; echo "FAILED: $fails"; }
[ "$fails" -eq 0 ]
