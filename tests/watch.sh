#!/bin/sh
# End-to-end test of what the portal does when updating stops somewhere:
# what it counts, where it says so, and the mail it sends, to a real mail
# server.
#
#   sh tests/watch.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), and a mail
# server in a throwaway container. It checks:
#
#   1. an account asks, on its own page, to be told by mail, and cannot
#      without an email address
#   2. a device whose scan could not check a kind of update is said to be
#      that at once, and nothing is mailed about what is not news yet
#   3. forty days on (the database is told so, with the portal stopped):
#      one message arrives, which says what is new and where to see it; the
#      Dashboard page counts the device whose update has waited too long
#      and the policy that covers no device, and both lead to them
#   4. the rule about waiting can be switched off
#   5. after a restart nothing that was told is told again, and devices
#      that go quiet meanwhile (their day of silence is over twenty seconds
#      after the database is told so) are the only news of the next message
#
# The portal looks at what needs attention a minute after it starts, so
# this takes about three minutes. Needs a container engine that can fetch
# the mail server's image, and curl. Installs nothing.
set -u
PB=${1:?usage: watch.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${WATCH_TEST_PORT:-18580}
URL=http://127.0.0.1:$PORT
SMTP=$((PORT + 1)) API=$((PORT + 2))
IMAGE=axllent/mailpit:v1.31.4
DIR=$(mktemp -d)
JAR=$DIR/erin
fails=0

cannot() { echo "CANNOT RUN: $1"; exit 3; }
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
get() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
count() { grep -o "$1" | wc -l | tr -d ' '; }
command -v docker >/dev/null 2>&1 || cannot "there is no container engine to run a mail server in"
docker image inspect "$IMAGE" >/dev/null 2>&1 || docker pull -q "$IMAGE" >/dev/null 2>&1 || cannot "the image $IMAGE could not be fetched"
docker rm -f pbtest-watch-mail >/dev/null 2>&1
docker run -d --name pbtest-watch-mail --memory 256m -p "127.0.0.1:$SMTP:1025" -p "127.0.0.1:$API:8025" "$IMAGE" --smtp-auth-accept-any --smtp-auth-allow-insecure >/dev/null ||
	cannot "the mail server did not start"
arrived() { curl -s --max-time 10 "http://127.0.0.1:$API/api/v1/messages" | sed -n 's/.*"total":\([0-9]*\).*/\1/p'; }
newest() {
	id=$(curl -s --max-time 10 "http://127.0.0.1:$API/api/v1/messages" | sed -n 's/.*"messages":\[{"ID":"\([^"]*\)".*/\1/p')
	curl -s --max-time 10 "http://127.0.0.1:$API/api/v1/message/$id"
}
# field message name: one field of a message as the mail server gives it.
# The message goes in by printf: echo would turn the \n inside its text
# into the end of a line, and what is left is no JSON.
field() { printf '%s' "$1" | python3 -I -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$2"; }
for _ in $(seq 1 40); do
	[ "$(arrived)" = 0 ] && break
	sleep 0.5
done
[ "$(arrived)" = 0 ] || cannot "the mail server did not come up"
start() {
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in $(seq 1 60); do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
stop() {
	kill "$PID" 2>/dev/null
	wait "$PID" 2>/dev/null
}
finish() {
	stop
	docker rm -f pbtest-watch-mail >/dev/null 2>&1
	pb_databases_drop
	rm -rf "$DIR"
}
trap finish EXIT
# mail n: waits, for as long as the portal's first look takes, for the mail
# server to hold n messages, and says how many it holds then.
mail() {
	for _ in $(seq 1 100); do
		[ "$(arrived)" = "$1" ] && break
		sleep 1
	done
	arrived
}
start

echo "1. an account asks to be told"
check "the administrator signs in" "$(code -c "$DIR/token" --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 303
C0=$(curl -s -b "$DIR/token" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "an account without an email address is made" "$(code -b "$DIR/token" -d "csrf=$C0" -d name=erin -d role=admin -d password=erin-password-12345 $URL/accounts)" 303
check "and signs in" "$(code -c "$JAR" -d name=erin -d token=erin-password-12345 $URL/login)" 303
CSRF=$(get /settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
post() { path=$1; shift; code -b "$JAR" -d "csrf=$CSRF" "$@" "$URL$path"; }
check "the Settings page has the three settings of watching, as they come" "$(get /settings | count 'id="stuck_days"[^>]*value="30"\|id="alert_silent_hours"[^>]*value="24"\|id="alert_unchecked_hours"[^>]*value="24"')" 3
check "mail goes to the server of this test" "$(post /settings -d mail_host=127.0.0.1 -d mail_port=$SMTP -d mail_security=none --data-urlencode mail_from=portal@example.org -d mail_user=)" 303
check "the account page offers the mail, unticked" "$(get /account | count 'name="alerts" value="1">')" 1
check "without an email address it is refused, and says what to do" "$(curl -s --max-time 20 -b "$JAR" -d "csrf=$CSRF" -d alerts=1 $URL/account/alerts | count 'Give your account an email address first')" 1
check "an address is given" "$(post /account/profile --data-urlencode email=erin@example.org -d current=erin-password-12345)" 303
check "and now it is taken" "$(post /account/alerts -d alerts=1)" 303
check "the page shows the box ticked, and that nothing was sent yet" "$(get /account | count 'name="alerts" value="1" checked\|Nothing has been sent yet: nothing needed attention')" 2

echo "2. what is wrong is said at once, and mailed only when it is news"
token() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
enroll() { T=$(token); curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }
FINE=$(enroll fine-01) HALF=$(enroll half-01) WAIT=$(enroll waiting-01)
check "a device with nothing wrong reports" "$(report "$FINE" '{"hostname":"fine-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"],"updates":[]}')" 200
check "one whose scan could not check apt" "$(report "$HALF" '{"hostname":"half-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"],"updates":[],"errors":{"apt":"its list of what can be updated could not be refreshed"}}')" 200
check "and one with an update pending" "$(report "$WAIT" '{"hostname":"waiting-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"],"updates":[{"provider":"apt","name":"openssl","current":"3.0.13-1","target":"3.0.13-2","security":true}]}')" 200
check "a tag no device has is made" "$(post /tags -d name=nowhere -d kind=manual)" 303
check "and a policy for the devices that have it" "$(post /jobs -d policy=1 -d title=Nightly -d tag=nowhere -d mode=security -d 'cron=0 3 * * *' -d reboot=never -d min_age=0)" 303
dash=$(get /dashboard)
check "the Dashboard page counts the device that could not check, and two up to date of three" "$(echo "$dash" | count '<strong>1</strong><span>could not check everything</span>\|<strong>1</strong><span>up to date, of 3 reporting</span>')" 2
check "it counts nothing as waiting too long, and no policy yet" "$(echo "$dash" | count 'has waited 30 days or longer\|not doing')" 0
check "the list of devices says so of that device alone" "$(get '/?of=state:unchecked' | count 'href="/devices/[0-9a-f]*">half-01</a>\|href="/devices/[0-9a-f]*">fine-01</a>')" 1

echo "3. forty days on, one message says what is new and where to see it"
stop
"$PB" portal test-database waited "$PATCHBREECH_DATABASE" >/dev/null 2>&1
check "the database was told that forty days have passed" "$?" 0
start
check "the session is still good" "$(code -b "$JAR" $URL/dashboard)" 200
check "one message arrives" "$(mail 1)" 1
m=$(newest)
check "it is to the account's address, from the portal's" "$(echo "$m" | count '"Address":"erin@example.org"\|"Address":"portal@example.org"')" 2
check "its subject says what is new" "$(field "$m" Subject)" "Updating needs attention: 1 device could not check for updates, 1 device with an update waiting too long, 1 policy not doing its work"
text=$(field "$m" Text)
check "it says how long, and where to see each" "$(echo "$text" | count "could not be checked for 24 hours or longer\|$URL/?of=state:unchecked\|an update has waited 30 days or longer\|$URL/?of=state:stuck\|Nightly: covers no device\|$URL/policies")" 6
check "and how things stand in all" "$(echo "$text" | count 'As things stand now, in all: 0 devices have stopped reporting, 1 could not check for updates, 1 has an update waiting too long, 1 policy is not doing its work.')" 1
dash=$(get /dashboard)
check "the Dashboard page counts the device whose update has waited, and the policy" "$(echo "$dash" | count 'href="/?of=state:stuck"><strong>1</strong><span>where an update has waited 30 days or longer</span>\|href="/policies"><strong>1</strong><span>policy that is not doing its work</span>')" 2
stuck=$(get '/?of=state:stuck')
check "the count leads to that device and no other" "$(echo "$stuck" | count 'href="/devices/[0-9a-f]*">waiting-01</a>') $(echo "$stuck" | count 'href="/devices/[0-9a-f]*">')" "1 1"
check "which is labeled with how long" "$(echo "$stuck" | count '<span class="label warn">waiting 40 days</span>')" 1
check "the Policies page says what is wrong with the policy" "$(get /policies | count '<span class="label danger">covers no device</span>')" 1
check "and the activity record has it" "$(get '/activity?q=needs+attention' | count 'Policy &#34;Nightly&#34; needs attention: it covers no device')" 1
check "the account page says when mail was last sent" "$(get /account | count 'Last sent ')" 1

echo "4. the rule about waiting can be switched off"
check "nought days is saved" "$(post /settings -d stuck_days=0)" 303
check "and the Dashboard page counts no device as waiting too long" "$(get /dashboard | count 'where an update has waited')" 0
check "nor is the device labeled" "$(get / | count 'waiting 40 days')" 0
check "thirty days again" "$(post /settings -d stuck_days=30)" 303
check "and it is counted again" "$(get /dashboard | count 'where an update has waited 30 days or longer')" 1

echo "5. what was told is not told again; what is new is"
stop
"$PB" portal test-database quiet "$PATCHBREECH_DATABASE" >/dev/null 2>&1
check "the database was told that every device last reported a day ago, all but twenty seconds" "$?" 0
start
check "a second message arrives" "$(mail 2)" 2
m=$(newest)
check "its subject has the devices that stopped, and nothing it said before" "$(field "$m" Subject)" "Updating needs attention: 3 devices stopped reporting"
check "in all, the policy is still there, and a device that stopped is counted as that alone" "$(field "$m" Text | count 'As things stand now, in all: 3 devices have stopped reporting, 0 could not check for updates, 0 have an update waiting too long, 1 policy is not doing its work.')" 1
check "unticked" "$(post /account/alerts)" 303
check "the page shows it so" "$(get /account | count 'name="alerts" value="1" checked')" 0
check "the portal's log has no error" "$(grep -c 'level=error' "$DIR/portal.out")" 0

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
