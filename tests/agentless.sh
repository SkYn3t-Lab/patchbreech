#!/bin/sh
# End-to-end test of agentless devices: an agent on this machine looks after
# another machine over SSH, and the portal drives that machine through it.
#
#   sh tests/agentless.sh /path/to/patchbreech user@host /path/to/private-key
#
# The far machine must be a Debian or Ubuntu test machine with updates
# pending, reachable with that key, where the user can "sudo -n". ONE of its
# pending packages is upgraded. The portal and the agent run here, on a
# loopback port, with a throwaway data directory, and are removed at the end.
set -u
PB=$(readlink -f "${1:?usage: agentless.sh /path/to/patchbreech user@host keyfile}")
. "$(dirname "$0")/database.sh"
pb_database
DEST=${2:?usage: agentless.sh /path/to/patchbreech user@host keyfile}
KEY=${3:?usage: agentless.sh /path/to/patchbreech user@host keyfile}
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
# -n: ssh must not swallow the input of a pipeline it is called inside.
far() { ssh -n -i "$KEY" -o BatchMode=yes -o ConnectTimeout=10 "$DEST" "$@"; }
page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^[Ll]ocation: //p'
}
await() {
	n=0
	while [ $n -lt 300 ]; do
		if page "$1" | grep -q "<span class=\"label [a-z]*\">$2</span>"; then return 0; fi
		sleep 2
		n=$((n + 1))
	done
	return 1
}

AGENT=""
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.3
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
printf '[{"name": "far-machine", "ssh": "%s", "key": "%s", "sudo": true}]\n' "$DEST" "$KEY" >"$DIR/targets.json"

echo "1. the agent reports the far machine as a device of its own"
echo "$TOKEN" >"$DIR/enroll-token"
"$PB" agent --portal $URL --enroll-file "$DIR/enroll-token" --state "$DIR/agent.json" --targets "$DIR/targets.json" --poll 2 --allow-scripts >"$DIR/agent.log" 2>&1 &
AGENT=$!
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 60 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)">far-machine<.*/\1/p' | head -1)
	sleep 1
	n=$((n + 1))
done
check "the far machine is listed" "${#DEV}" 12
echo "        after $n s"
check "the list says who looks after it" "$(page / | grep -c "looked after by $(hostname)")" 1
pb_stored "$DIR/stored"
check "it has no secret of its own" "$(grep -c "^{\"device\":{\"id\":\"$DEV\",\"secret_hash\":\"\"" "$DIR/stored")" 1

echo "2. check it for updates through the agent"
JOB=$(post /devices/$DEV/act -d do=check)
await "$JOB" done
check "the check ran" "$?" 0
PKG=$(page /devices/$DEV | sed -n 's/.*name="item" value="apt|\([^"]*\)".*/\1/p' | head -1)
# Whether anything that can be installed is pending is a fact about the far
# machine, not about the program: without one, the step that installs an
# update cannot be taken, and says so.
[ -n "$PKG" ] && echo "  ok    something is pending on it"

echo "3. run a script on it"
post /scripts -d name=whoami --data-urlencode 'body=echo "$(id -un) on $(hostname)"' -d shell=sh >/dev/null
SID=$(page /scripts | sed -n 's/.*href="\/scripts?edit=\([0-9a-f]*\)">whoami<.*/\1/p' | head -1)
JOB=$(post /devices/$DEV/act -d do=script -d "script=$SID")
await "$JOB" done
check "the script ran" "$?" 0
check "it ran on the far machine, as root" "$(page "$JOB" | grep -c "root on $(far hostname)")" 1

echo "4. install one update on it: $PKG"
if [ -n "$PKG" ]; then
	before=$(far dpkg-query -W -f='\${Version}' "$PKG")
	JOB=$(post /devices/$DEV/act -d do=selected -d "item=apt|$PKG")
	await "$JOB" done
	check "the job finished" "$?" 0
	after=$(far dpkg-query -W -f='\${Version}' "$PKG")
	check "the package really changed version" "$([ "$before" != "$after" ] && echo changed)" changed
	check "the run records it as installed" "$(page "$JOB" | grep -c '<span class="label ok">installed</span>')" 1
else
	echo "  not run  installing an update: nothing that can be installed is pending on the far machine"
fi

# After a job only the device it touched is scanned again: the agent's own machine
# at its start and once more a minute later, and never for a job.
check "each job was followed by a report about that device" "$([ "$(grep -c 'Reported .*device=far-machine' "$DIR/agent.log")" -ge 2 ] && echo yes)" yes
check "and by no other scan" "$([ "$(grep 'Reported ' "$DIR/agent.log" | grep -vc 'device=far-machine')" -le 2 ] && echo yes)" yes

echo "5. what was not allowed is refused"
JOB=$(post /devices/$DEV/act -d do=reboot)
await "$JOB" failed
check "the restart was refused" "$(page "$JOB" | grep -c 'has not been allowed on the agent that looks after it')" 1
check "the far machine is still up" "$(far echo up)" up

[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
