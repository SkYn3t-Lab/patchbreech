#!/bin/sh
# End-to-end test of the mark that says what installing an update takes.
#
#   sh tests/impact.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, gives
# it two made-up devices with updates of each of the four classes, and
# checks the marks, the filters, the tags and the job setting that go with
# them. Installs nothing.
set -u
PB=${1:?usage: impact.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${IMPACT_TEST_PORT:-18499}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
get() { curl -s --max-time 10 -b "$JAR" "$URL$1"; }
count() { grep -o "$1" | wc -l | tr -d ' '; }
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}

"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.out" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(get /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
join() { # hostname -> "id.secret"
	T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
	curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"$1\"}" $URL/api/v1/enroll |
		sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'
}
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }

A=$(join web-01)
B=$(join db-01)
check "a device reports one update of each class, and one that is held" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.24.0","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true},
 {"provider":"apt","name":"linux-image-generic","current":"6.8.0-60","target":"6.8.0-61","security":true},
 {"provider":"apt","name":"openssh-server","current":"1:9.6p1-1","target":"1:9.6p1-2"},
 {"provider":"apt","name":"systemd","current":"255.4","target":"256.1"},
 {"provider":"apt","name":"held-back","current":"1.0","blocked":"kept back"}]}')" 200
check "a second device reports routine updates only" "$(report "$B" '{"hostname":"db-01","os":"linux","arch":"amd64","agent":"0.24.0","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true},
 {"provider":"apt","name":"tzdata","current":"2025a","target":"2025b"}]}')" 200
AID=${A%.*}
BID=${B%.*}

echo "1. the Patches page"
page=$(get /patches)
check "every update carries a mark" "$(echo "$page" | count 'class="label impact-')" 5
check "curl is routine" "$(echo "$page" | grep -A1 '<strong>curl</strong>' | count 'impact-routine')" 1
check "a kernel needs a restart" "$(echo "$page" | grep -A1 '<strong>linux-image-generic</strong>' | count 'impact-restart"')" 1
check "the way into the machine may need hands" "$(echo "$page" | grep -A1 '<strong>openssh-server</strong>' | count 'impact-hands')" 1
check "a new major version of the init system is both" "$(echo "$page" | grep -A1 '<strong>systemd</strong>' | count 'impact-restart-hands')" 1
check "each mark says why" "$(echo "$page" | count 'title="A new kernel is used only after a restart."')" 1
check "the reason for a major version names the versions" "$(echo "$page" | count '255 to 256')" 1
check "the filters count each class" "$(echo "$page" | tr -d '\n' | grep -o 'href="/patches?impact=routine">routine <span class="count">2</span>' | wc -l | tr -d ' ')" 1
check "choosing a class shows only it" "$(get '/patches?impact=restart' | count 'name="item" value="apt|')" 1
check "and it is the kernel" "$(get '/patches?impact=restart' | count 'value="apt|linux-image-generic"')" 1
check "an unknown class shows everything" "$(get '/patches?impact=nonsense' | count 'name="item" value="apt|')" 5
check "the routine ones can be ticked in one go" "$(get '/patches?tick=routine' | count 'aria-label="Choose [a-z-]*" checked')" 2

echo "2. a device's page"
page=$(get /devices/$AID)
check "its updates carry the marks" "$(echo "$page" | count 'class="label impact-')" 4
check "the held one carries none" "$(echo "$page" | grep -A6 '<strong>held-back</strong>' | count 'impact-')" 0
check "the page can be filtered by class" "$(get "/devices/$AID?show=impact:hands" | count '<strong>[a-z-]*</strong></td>')" 1
check "the filter counts are offered" "$(echo "$page" | tr -d '\n' | grep -o 'show=impact%3Arestart-hands">restart, may need hands <span class="count">1</span>' | wc -l | tr -d ' ')" 1

echo "3. tags"
page=$(get /)
check "the device with a restart update pending gets that tag" "$(get /devices/$AID | count '>updates-need-restart<')" 1
check "and the tag for what may need hands" "$(get /devices/$AID | count '>updates-need-hands<')" 1
check "and for both" "$(get /devices/$AID | count '>updates-need-restart-and-hands<')" 1
check "the other device gets only the routine tag" "$(get /devices/$BID | count '>updates-need-[a-z-]*<')" 0
check "which both have" "$(get /devices/$BID | count '>updates-routine<')" 1
check "a tag of one's own can use a class" "$(code -b "$JAR" -d "csrf=$CSRF" -d name=careful -d kind=dynamic -d impact=hands $URL/tags)" 303
check "and lands on the right device" "$(get /devices/$AID | count '>careful<')" 1
check "and not on the other" "$(get /devices/$BID | count '>careful<')" 0

echo "4. a job that installs only some classes"
check "the form offers the narrowing" "$(get /jobs/new | count 'name="only"')" 1
J=$(curl -s -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" -d title=Careful -d "device=$AID" -d mode=security -d only=routine -d when=now -d reboot=never $URL/jobs | tr -d '\r' | sed -n 's/^Location: //p')
check "a narrowed job is saved" "$(echo "$J" | grep -c '^/jobs/')" 1
check "its page says what it leaves out" "$(get "$J" | count 'only those that need no restart and no person')" 1
check "the list of jobs says so too" "$(get /jobs | count 'only those that need no restart and no person')" 1
TASK=$(curl -s -H "Authorization: Bearer $A" -H 'Content-Type: application/json' -d '{"caps":{"root":true}}' $URL/api/v1/poll)
check "the agent is handed the narrowing joined to the mode" "$(echo "$TASK" | count '"mode":"security+routine"')" 1
check "an unknown narrowing is dropped" "$(curl -s -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" -d title=Odd -d "device=$BID" -d mode=all -d only=whatever -d when=now -d reboot=never $URL/jobs | tr -d '\r' | sed -n 's/^Location: //p' | while read -r j; do get "$j" | count 'only those'; done)" 0

echo "5. the spreadsheet"
check "it has a column for what installing takes" "$(get /patches.csv | head -1 | count 'installing takes,why')" 1
check "and says restart for the kernel" "$(get /patches.csv | grep -c '^web-01,.*,apt,linux-image-generic,.*,yes,,restart,A new kernel')" 1
check "and nothing for what cannot be installed" "$(get /patches.csv | grep -c '^web-01,.*,apt,held-back,1.0,,,kept back,,$')" 1

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
