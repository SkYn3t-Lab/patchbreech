#!/bin/sh
# End-to-end test of roll-out across a job's devices.
#
#   sh tests/rollout.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and
# plays three devices by hand over the agent's own API: each asks for work
# and reports a result when the test says so. That makes the order exact:
# which device is given work, which is held back, and what happens to the
# rest when one fails.
set -u
PB=${1:?usage: rollout.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${PORTAL_TEST_PORT:-18487}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.3
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(curl -s -b "$JAR" $URL/add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() { # hostname -> "id.secret", after one report so that the device is known
	who=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enrol |
		sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
	curl -s -o /dev/null -H "Authorization: Bearer $who" -H 'Content-Type: application/json' \
		-d "{\"hostname\":\"$1\",\"os\":\"linux\",\"arch\":\"amd64\",\"interval\":3600,\"providers\":[\"apt\"],\"updates\":[]}" $URL/api/v1/report
	echo "$who"
}
# ask device -> the id of the work it is given, or nothing
ask() {
	curl -s -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d '{"caps":{"root":true}}' $URL/api/v1/poll |
		sed -n 's/.*"tasks":\[{"id":"\([0-9a-f]*\)".*/\1/p'
}
# tell device task state
tell() {
	curl -s -o /dev/null -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "{\"id\":\"$2\",\"state\":\"$3\",\"results\":[]}" $URL/api/v1/result
}
# job rollout -> the job's address
job() {
	curl -s -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" -d "title=Roll $1" -d "device=${A%.*}" -d "device=${B%.*}" -d "device=${C%.*}" \
		-d mode=all -d when=now -d reboot=never -d "rollout=$1" $URL/jobs | tr -d '\r' | sed -n 's/^Location: //p'
}
# count job state -> how many of the job's runs are in that state
count() { curl -s -b "$JAR" "$URL$1" | grep -o "</strong> <span class=\"label [a-z]*\">$2</span>" | wc -l; }

A=$(join alpha)
B=$(join bravo)
C=$(join charlie)

echo "1. all at once"
J=$(job "")
check "every device is given the work" "$([ -n "$(ask "$A")" ] && [ -n "$(ask "$B")" ] && [ -n "$(ask "$C")" ] && echo yes)" yes
check "none is held" "$(count "$J" held)" 0

echo "2. one at a time"
J=$(job serial)
check "two devices are held at the start" "$(count "$J" held)" 2
check "a held device is given nothing" "$(ask "$B")$(ask "$C")" ""
T=$(ask "$A")
check "the first device, by name, is given the work" "${#T}" 16
check "still nothing for the others while it works" "$(ask "$B")$(ask "$C")" ""
tell "$A" "$T" done
check "when it finishes cleanly the second has its turn" "$(count "$J" held)" 1
check "and the third is still given nothing" "$(ask "$C")" ""
T=$(ask "$B")
check "the second is given the work" "${#T}" 16
tell "$B" "$T" failed
check "when it fails the third is skipped" "$(count "$J" skipped)" 1
check "and is never given the work" "$(ask "$C")" ""
pb_stored "$DIR/stored"
check "the record says the roll-out stopped" "$(grep -c '^{"event":.*Roll-out of .* stopped' "$DIR/stored")" 1

echo "3. one first, then the rest"
J=$(job canary)
check "two devices are held at the start" "$(count "$J" held)" 2
T=$(ask "$A")
tell "$A" "$T" done
check "when the first finishes cleanly the rest go together" "$(count "$J" queued)" 2
TB=$(ask "$B")
TC=$(ask "$C")
check "both are given the work" "${#TB}${#TC}" 1616
tell "$B" "$TB" done
tell "$C" "$TC" done
check "all three finished" "$(count "$J" done)" 3

echo "4. cancelling a device that is waiting its turn stops the roll-out"
J=$(job serial)
HELD=$(curl -s -b "$JAR" "$URL$J" | awk '/<strong>charlie<\/strong>/ { found = 1 } found && match($0, /\/tasks\/[0-9a-f]+\/cancel/) { print substr($0, RSTART + 7, 16); exit }')
check "the last device's waiting run can be cancelled" "${#HELD}" 16
T=$(ask "$A")
curl -s -o /dev/null -b "$JAR" -d "csrf=$CSRF" $URL/tasks/$HELD/cancel
tell "$A" "$T" done
check "one was cancelled and the one after the first was skipped" "$(count "$J" cancelled)$(count "$J" skipped)" 11
check "a roll-out that does not exist is refused" "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -d "csrf=$CSRF" -d title=bad -d "device=${A%.*}" -d mode=all -d when=now -d reboot=never -d rollout=sideways $URL/jobs)" 400

echo
[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
