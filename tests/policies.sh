#!/bin/sh
# End-to-end test of policies: jobs that stand and patch by themselves.
#
#   sh tests/policies.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, gives
# it a made-up device, and checks that a policy is validated, shows what it
# would do, sends a device only what it allows, and asks first when told
# to; and that a job on as many devices as a setting says waits for somebody
# who had no part in it. Installs nothing.
set -u
PB=${1:?usage: policies.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${POLICIES_TEST_PORT:-18502}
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
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
A=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"web-01\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
AID=${A%.*}
check "a device reports" "$(code -H "Authorization: Bearer $A" -H 'Content-Type: application/json' -d '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.26.0","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true},
 {"provider":"apt","name":"openssl","current":"3.0.13-1","target":"3.0.13-2","security":true},
 {"provider":"apt","name":"postgresql-16","current":"16.4","target":"16.8","security":true},
 {"provider":"apt","name":"linux-image-generic","current":"6.8.0-60","target":"6.8.0-61","security":true},
 {"provider":"apt","name":"tzdata","current":"2025a","target":"2025b"}]}' $URL/api/v1/report)" 200
make() { curl -s -b "$JAR" -o /dev/null -D - -w '%{http_code}' -d "csrf=$CSRF" -d policy=1 -d "device=$AID" -d reboot=never "$@" $URL/jobs | tr -d '\r'; }
where() { sed -n 's/^Location: //p'; }

echo "1. the pages"
check "the Policies page needs a session" "$(code $URL/policies)" 303
check "it opens, and says there are none yet" "$(get /policies | count 'No policies yet')" 1
check "Jobs has it as a tab" "$(get /jobs | count '<a href="/policies">Policies</a>')" 1
form=$(get /policies/new)
check "the form is a policy's" "$(echo "$form" | count 'name="policy" value="1"')" 1
check "it offers the wait, the exclusions and the approval" "$(echo "$form" | count 'name="min_age"\|name="exclude"\|name="approve"')" 3
check "it starts on security fixes that are routine, after three days" "$(echo "$form" | count 'value="security" checked\|value="routine" selected\|name="min_age" type="number" min="0" max="365" step="1" value="3"')" 3
check "it has no 'now' or 'once'" "$(echo "$form" | count 'name="when" value="now"\|name="when" value="once"')" 0
check "an ordinary job's form has none of this" "$(get /jobs/new | count 'name="min_age"\|name="exclude"\|name="approve"\|name="policy"')" 0

echo "2. what is refused"
check "a policy with no schedule" "$(make -d title=P -d mode=security -d cron= | tail -1)" 400
check "a schedule that is not one" "$(make -d title=P -d mode=security -d 'cron=whenever' | tail -1)" 400
check "a policy that installs nothing" "$(make -d title=P -d mode=none -d 'cron=0 3 * * *' | tail -1)" 400
check "a wait of years" "$(make -d title=P -d mode=security -d 'cron=0 3 * * *' -d min_age=999 | tail -1)" 400
check "a pattern that is not one" "$(make -d title=P -d mode=security -d 'cron=0 3 * * *' --data-urlencode 'exclude=[' | tail -1)" 400
check "nothing was saved" "$(get /policies | count 'No policies yet')" 1

echo "3. a policy that does not wait"
P=$(make -d title=Nightly -d mode=security -d only=routine -d 'cron=0 3 * * *' -d min_age=0 --data-urlencode 'exclude=openssl' | where)
check "it is saved" "$(echo "$P" | grep -c '^/jobs/')" 1
page=$(get "$P")
check "its page belongs to Policies" "$(echo "$page" | count '<a href="/policies">Policies</a>')" 1
check "it says what it does" "$(echo "$page" | count 'only those that need no restart and no person, never openssl')" 1
check "it shows what it would do now" "$(echo "$page" | count 'What it would do if it ran now')" 1
check "it would install curl and nothing else" "$(echo "$page" | tr -d '\n' | grep -o 'data-label="Would install"><span class="count">1</span> <span class="label">curl</span>' | wc -l | tr -d ' ')" 1
check "it would leave the excluded one, saying why" "$(echo "$page" | count 'title="Never installed by this policy: its name matches openssl."')" 1
check "and the database and the kernel, saying why" "$(echo "$page" | count 'title="Left for a job that allows it: ')" 2
check "the list of policies has it" "$(get /policies | count '>Nightly</a>')" 1
check "with what it would do now" "$(get /policies | count '1 update on 1 device')" 1
check "the list of jobs does not" "$(get /jobs | count '>Nightly</a>')" 0
check "it is not waiting for anything" "$(echo "$page" | count 'waits for approval')" 0
curl -s -b "$JAR" -d "csrf=$CSRF" -o /dev/null "$URL$P/run"
TASK=$(curl -s -H "Authorization: Bearer $A" -H 'Content-Type: application/json' -d '{"caps":{"root":true}}' $URL/api/v1/poll)
check "run by hand, the device is sent the narrowing in the mode" "$(echo "$TASK" | count '"mode":"security+routine"')" 1
check "and what never to install" "$(echo "$TASK" | count '"exclude":\["openssl"\]')" 1
check "and nothing as too new" "$(echo "$TASK" | count '"young"')" 0

echo "4. a policy that waits"
W=$(make -d title=Patient -d mode=all -d 'cron=0 4 * * *' -d min_age=3 | where)
check "it is saved" "$(echo "$W" | grep -c '^/jobs/')" 1
check "it says how long it waits" "$(get "$W" | count 'once they have been available for 3 days')" 1
check "everything is too new, so it would install nothing" "$(get "$W" | tr -d '\n' | grep -o 'data-label="Would install"><span class="meta">nothing</span>' | wc -l | tr -d ' ')" 1
check "and says why for each" "$(get "$W" | count 'title="Not yet: it has not been available on this device')" 5
check "the list says so" "$(get /policies | count 'nothing to install')" 1

echo "5. a policy that asks first"
Q=$(make -d title=Careful -d mode=all -d 'cron=0 5 * * *' -d min_age=0 -d approve=on | where)
check "it is saved" "$(echo "$Q" | grep -c '^/jobs/')" 1
check "it says somebody approves each run" "$(get "$Q" | count 'after somebody approves each run')" 1
check "approving when it is not waiting is refused" "$(code -b "$JAR" -d "csrf=$CSRF" "$URL$Q/approve")" 400
check "so is skipping" "$(code -b "$JAR" -d "csrf=$CSRF" "$URL$Q/skip")" 400

echo "6. who may"
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=vera -d role=viewer -d password=viewer-password-123 -o /dev/null $URL/accounts
code -c "$DIR/vera" -d name=vera -d token=viewer-password-123 $URL/login >/dev/null
check "a viewer sees the policies" "$(code -b "$DIR/vera" $URL/policies)" 200
check "a viewer may not open the form" "$(code -b "$DIR/vera" $URL/policies/new)" 403
VC=$(curl -s -b "$DIR/vera" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "nor run one" "$(code -b "$DIR/vera" -d "csrf=$VC" "$URL$P/run")" 403
check "deleting one goes back to Policies" "$(curl -s -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" "$URL$W/delete" | tr -d '\r' | where)" /policies
check "and it is gone" "$(get /policies | count '>Patient</a>')" 0

echo "7. a second person"
for who in ann bob; do
	curl -s -b "$JAR" -d "csrf=$CSRF" -d name=$who -d role=operator -d password=$who-password-12345 -o /dev/null $URL/accounts
	code -c "$DIR/$who" -d name=$who -d token=$who-password-12345 $URL/login >/dev/null
	curl -s -b "$DIR/$who" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/$who.csrf"
done
by() { who=$1; path=$2; shift 2; curl -s -b "$DIR/$who" -o /dev/null -D - -w '%{http_code}' -d "csrf=$(cat "$DIR/$who.csrf")" "$@" "$URL$path" | tr -d '\r'; }
sees() { curl -s --max-time 10 -b "$DIR/$1" "$URL$2"; }
check "a job on one device or more needs one" "$(code -b "$JAR" -d "csrf=$CSRF" -d approve_from=1 $URL/settings)" 303
J=$(by ann /jobs -d title=Restart -d "device=$AID" -d mode=none -d reboot=always -d when=now | where)
check "a job is made" "$(echo "$J" | grep -c '^/jobs/')" 1
check "it waits, and says for whom" "$(sees ann "$J" | count 'waits for approval by a second person')" 1
check "who made it is offered no approval" "$(sees ann "$J" | count 'Approve and run') $(sees ann "$J" | count 'id="secondperson"')" "0 1"
check "and is refused one" "$(by ann "$J/approve" | tail -1)" 400
check "the device is given nothing" "$(curl -s -H "Authorization: Bearer $A" -H 'Content-Type: application/json' -d '{"caps":{"root":true}}' $URL/api/v1/poll | count '"title":"Restart"\|"job_title":"Restart"')" 0
check "the list of jobs says that it waits" "$(sees bob /jobs | count 'waits for approval</span>')" 1
check "somebody else approves it" "$(by bob "$J/approve" | tail -1)" 303
check "and it is under way" "$(sees bob "$J" | count 'waits for approval')" 0
check "the record says who" "$(get /activity | count 'Approved job')" 1
check "with the setting off a job starts at once" "$(code -b "$JAR" -d "csrf=$CSRF" -d approve_from=0 $URL/settings) $(sees ann "$(by ann /jobs -d title=Alone -d "device=$AID" -d mode=none -d reboot=always -d when=now | where)" | count 'waits for approval')" "303 0"

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
