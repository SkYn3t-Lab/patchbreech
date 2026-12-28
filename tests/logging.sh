#!/bin/sh
# End-to-end test of logging in the portal, the agent and the gateway.
#
#   sh tests/logging.sh /path/to/patchbreech
#
# Starts a portal and a gateway on loopback ports with throwaway
# directories, joins this machine with a real agent scan, and checks that
# what should be in each log is there, that the portal shows it, and that
# no token, secret or password is in any of them. Installs nothing.
set -u
PB=${1:?usage: logging.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${LOGGING_TEST_PORT:-18495}
GPORT=$((PORT + 1))
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
atleast() { # description, actual, least
	if [ "$2" -ge "$3" ] 2>/dev/null; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want at least $3"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
finish() {
	kill "$PID" "${GPID:-}" "${SPID:-}" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}

echo "1. settings"
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/none" --log-level loud >"$DIR/bad.out" 2>&1
check "an unknown level stops the portal" "$?" 1
check "and says which levels there are" "$(grep -c 'debug, info, warn, error' "$DIR/bad.out")" 1

# A log server of the test's own, with a certificate only the test vouches for.
SPORT=$((PORT + 3))
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=127.0.0.1 -addext subjectAltName=IP:127.0.0.1 -keyout "$DIR/logs.key" -out "$DIR/logs.pem" 2>/dev/null
python3 -I "$(dirname "$0")/logserver.py" $SPORT "$DIR/logs.pem" "$DIR/logs.key" "$DIR/sent" &
SPID=$!
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" --log-server tls://127.0.0.1:$SPORT --log-server-ca "$DIR/logs.pem" >"$DIR/portal.out" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
TODAY=$(date +%F)
PL=$DIR/data/logs/portal-$TODAY.log
AL=$DIR/logs/agent-$TODAY.log
GL=$DIR/cache/logs/gateway-$TODAY.log
check "the portal keeps a log file for today in its data folder" "$([ -s "$PL" ] && echo yes)" yes
check "the log folder is private" "$(stat -c %a "$DIR/data/logs")" 700
check "the log file is private" "$(stat -c %a "$PL")" 600
check "the file and standard output hold the same lines" "$(cmp -s "$PL" "$DIR/portal.out" && echo same)" same
"$PB" portal --listen 127.0.0.1:$((PORT + 2)) --data "$DIR/none" --log-days 0 >"$DIR/bad.out" 2>&1
check "keeping logs for no days stops the portal" "$?" 1

echo "2. the portal's log"
check "a wrong token is refused" "$(code -d token=wrong-token-value $URL/login)" 401
check "a wrong password is refused" "$(code -d name=mallory -d token=wrong-password-value $URL/login)" 401
check "the refused token is logged as a warning" "$(grep -c 'level=warn msg="Sign-in refused" name="(administrator token)" from=127.0.0.1' "$PL")" 1
check "the refused name is logged" "$(grep -c 'msg="Sign-in refused" name=mallory' "$PL")" 1
check "the refused request is logged with its status" "$(grep -c 'level=warn msg="Request" method=POST path=/login status=401' "$PL")" 2
check "what was typed is not logged" "$(grep -c 'wrong-token-value\|wrong-password-value' "$PL")" 0
check "reading a page is not logged at the usual level" "$(grep -c 'method=GET' "$PL")" 0
check "the right token signs in" "$(code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 303
check "the sign-in is logged with who" "$(grep -c 'msg="Signed in with the administrator token" who=' "$PL")" 1
CSRF=$(curl -s -b "$JAR" $URL/add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
check "an enrollment token was made" "${#T}" 32
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(wc -l <"$DIR/sent")" -ge "$(($(wc -l <"$PL") - 2))" ] && break
	sleep 0.3
done
check "the log server is told of the sign-in, as something somebody did" "$(grep -c '^110 patchbreech-portal activity time=.* msg="Signed in with the administrator token" who=' "$DIR/sent")" 1
check "and of each refused one" "$(grep -c '^28 patchbreech-portal request time=.* path=/login status=401' "$DIR/sent")" 2
check "it has the lines the file has, from the first after it was named" "$(cut -d' ' -f4- "$DIR/sent" | grep -vxFf "$PL" | wc -l) $(grep -c 'The log is sent on to a log server' "$DIR/sent")" "0 1"
check "what was typed is not sent either" "$(grep -c 'wrong-token-value\|wrong-password-value' "$DIR/sent")" 0
"$PB" portal --listen 127.0.0.1:$((PORT + 2)) --data "$DIR/none" --log-server https://127.0.0.1:$SPORT >"$DIR/bad.out" 2>&1
check "an address that is no log server's stops the portal" "$? $(grep -c 'is not one of tls, tcp and udp' "$DIR/bad.out")" "1 1"

echo "3. the agent's log"
out=$(echo "$T" | "$PB" agent --portal $URL --enroll-file - --state "$DIR/agent.json" --once --log-level debug 2>&1)
check "the agent enrolled and reported" "$(echo "$out" | grep -c 'Reported')" 1
check "the agent keeps a log file for today beside its identity" "$([ -s "$AL" ] && echo yes)" yes
check "the agent's log file is private" "$(stat -c %a "$AL")" 600
atleast "every command it ran is in its log" "$(grep -c 'level=debug msg="Ran a command"\|level=debug msg="A command failed"' "$AL")" 1
check "each of those says how long it took" "$(grep 'msg="Ran a command"\|msg="A command failed"' "$AL" | grep -vc 'took=')" 0
out=$("$PB" agent --state "$DIR/agent.json" --once 2>&1)
check "at the usual level the commands are not written out" "$(echo "$out" | grep -c 'Ran a command')" 0
SECRET=$(sed -n 's/.*"secret": *"\([0-9a-f]*\)".*/\1/p' "$DIR/agent.json")
check "the agent has a secret to look for" "$([ ${#SECRET} -ge 32 ] && echo yes)" yes
check "the agent's secret is in no log" "$(cat "$AL" "$PL" | grep -c "$SECRET")" 0
check "the enrollment token is in no log" "$(cat "$AL" "$PL" | grep -c "$T")" 0
check "the administrator token is in no log" "$(cat "$AL" "$PL" | grep -c "$(cat "$DIR/data/admin-token")")" 0
check "the portal logged the enrollment" "$(grep -c 'msg="Enrolled device" device=' "$PL")" 1

echo "4. reading the logs in the portal"
check "the Logs page opens for the administrator" "$(code -b "$JAR" $URL/logs)" 200
check "it shows the refused sign-in" "$(curl -s -b "$JAR" $URL/logs | grep -c 'Sign-in refused')" 2
check "at the error level it does not" "$(curl -s -b "$JAR" "$URL/logs?level=error" | grep -c 'Sign-in refused')" 0
atleast "at the debug level it shows pages being read" "$(curl -s -b "$JAR" "$URL/logs?level=debug" | grep -c 'method=GET')" 1
atleast "the download holds every level" "$(curl -s -b "$JAR" $URL/logs.txt | grep -c 'level=debug')" 1
check "the Logs page needs a session" "$(code $URL/logs)" 303
check "today's file can be read as a day" "$(curl -s -b "$JAR" "$URL/logs?day=$TODAY" | grep -c 'Sign-in refused')" 2
check "a day's file does not hold what was not written out" "$(curl -s -b "$JAR" "$URL/logs?day=$TODAY&level=debug" | grep -c 'method=GET')" 0
check "today's file can be downloaded whole" "$(curl -s -b "$JAR" "$URL/logs.txt?day=$TODAY" | grep -c 'Sign-in refused')" 2
check "a day that is not a date falls back to now" "$(code -b "$JAR" "$URL/logs?day=../../etc/passwd")" 200
check "a search within the day finds the lines, whatever the case" "$(curl -s -b "$JAR" "$URL/logs?day=$TODAY&q=SIGN-IN+refused" | grep -c 'Sign-in refused')" 2
check "and says how many lines of the whole day hold it" "$(curl -s -b "$JAR" "$URL/logs?day=$TODAY&q=SIGN-IN+refused" | grep -c "2 lines hold that on $TODAY, of the whole day")" 1
check "a search that finds nothing says so" "$(curl -s -b "$JAR" "$URL/logs?day=$TODAY&q=no-line-was-ever-this" | grep -c 'No line holds that')" 1
check "the lines held now are searched too" "$(curl -s -b "$JAR" "$URL/logs?q=sign-in+refused" | grep -c 'Sign-in refused')" 2
check "a device's log is found by a piece of its name" "$(curl -s -b "$JAR" "$URL/logs?device=$(hostname | cut -c1-3)" | grep -c '<a class="chip" href="/logs?of=[0-9a-f]*">')" 1
check "a name no device has finds none, and says so" "$(curl -s -b "$JAR" "$URL/logs?device=no-device-is-called-this" | grep -c 'No device with that in its name has sent a log.')" 1
DEV=$(curl -s -b "$JAR" $URL/ | sed -n 's/.*href="\(\/devices\/[0-9a-f]*\)".*/\1/p' | head -1)
check "the device's page shows its agent's own log" "$(curl -s -b "$JAR" "$URL$DEV" | grep -c "This device's own log\|This device&#39;s own log")" 1
atleast "with the commands the agent ran" "$(curl -s -b "$JAR" "$URL$DEV" | grep -c 'Ran a command\|A command failed')" 1
check "and not its secret" "$(curl -s -b "$JAR" "$URL$DEV" | grep -c "$SECRET")" 0
ID=${DEV#/devices/}
check "the portal keeps the device's log in a file of its own" "$([ -s "$DIR/data/logs/device-$ID-$TODAY.log" ] && echo yes)" yes
pb_stored "$DIR/stored"
check "the device's record does not carry the log" "$(grep -c "^{\"device\":{\"id\":\"$ID\"" "$DIR/stored")$(grep "^{\"device\":{\"id\":\"$ID\"" "$DIR/stored" | grep -c 'Ran a command\|A command failed')" 10
atleast "the device's log opens as a page, at every level" "$(curl -s -b "$JAR" "$URL/logs?of=$ID" | grep -c 'level=debug')" 1
before=$(wc -l <"$DIR/data/logs/device-$ID-$TODAY.log")
"$PB" agent --state "$DIR/agent.json" --once >/dev/null 2>&1
after=$(wc -l <"$DIR/data/logs/device-$ID-$TODAY.log")
check "a later report adds its own lines and repeats none" "$(sort "$DIR/data/logs/device-$ID-$TODAY.log" | uniq -d | grep -c 'msg="patchbreech')" 0
atleast "and the file has grown" "$((after - before))" 1

echo "5. the gateway's log"
"$PB" gateway --listen 127.0.0.1:$GPORT --cache "$DIR/cache" --clients 127.0.0.0/8 >/dev/null 2>&1 &
GPID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code http://127.0.0.1:$GPORT/status)" = 200 ] && break
	sleep 0.3
done
check "a private destination is refused" "$(code -x http://127.0.0.1:$GPORT http://127.0.0.1:$PORT/login)" 403
check "the refusal is logged as a warning, with why" "$(grep -c 'level=warn msg="Request" method=GET path=127.0.0.1:'$PORT'/login status=403 .*note="refused: the destination is private or not on the list"' "$GL")" 1
check "a look at the status page is not logged" "$(grep -c 'path=/status' "$GL")" 0
check "the gateway's log files are not counted as kept package files" "$(curl -s http://127.0.0.1:$GPORT/status | grep -c '"cache_files":0')" 1

echo "6. faults, and the name of a request"
check "every answer of the portal names its request" "$(curl -s -o /dev/null -D - $URL/login | grep -ci '^x-request-id: [0-9a-f]\{12\}')" 1
ID=$(curl -s -o /dev/null -D - -d token=wrong $URL/login | tr -d '\r' | sed -n 's/^[Xx]-[Rr]equest-[Ii]d: //p')
check "and the line of a refused request in the log has that name" "$(grep -c "msg=\"Request\" method=POST path=/login .*id=$ID" "$PL")" 1
FF=$DIR/cache/logs/gateway-fault.log
check "a running program has a file for its last words, empty and private" "$(stat -c '%s %a' "$FF")" "0 600"
# SIGQUIT ends a Go program the way a fault of its runtime does: it says
# what every part of it was doing, and stops.
kill -QUIT "$GPID"
wait "$GPID" 2>/dev/null
check "ended that way, what it said is in the file" "$(grep -c '^SIGQUIT: quit' "$FF")" 1
"$PB" gateway --listen 127.0.0.1:$GPORT --cache "$DIR/cache" --clients 127.0.0.0/8 >/dev/null 2>&1 &
GPID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code http://127.0.0.1:$GPORT/status)" = 200 ] && break
	sleep 0.3
done
check "its next start says in the log that the last run ended in a fault, and where to read it" "$(grep -c 'level=error msg="The last run of this program ended in a fault of its own. What it said is kept" file=.*gateway-fault.log.before' "$GL")" 1
check "what it said is kept under that name, and the file is empty for this run" "$(grep -c '^SIGQUIT: quit' "$FF.before") $(stat -c %s "$FF")" "1 0"

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
