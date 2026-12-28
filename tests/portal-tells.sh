#!/bin/sh
# End-to-end test of who is told of a job, goals with a date, device lists
# and co-owners.
#
#   sh tests/portal-tells.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), and a listener
# that stands for a program, and checks:
#
#   1. a job that names a webhook calls it when it starts and when it ends
#   2. a goal is set, counted and removed
#   3. a device list shows what would change, then tags the device that is
#      there and the one that enrolls later
#   4. a co-owner handles the one job that names them and no other
#
# Mail and single sign-on are covered by the unit tests, whose stand-in mail
# server and identity provider need no machine. Needs curl and python3.
# Installs nothing.
set -u
PB=${1:?usage: portal-tells.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${TELLS_TEST_PORT:-18660}
HEARS=$((PORT + 1))
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/erin
fails=0
PID='' LPID=''

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
get() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
# has page-text -> yes when what comes in holds it
has() { if grep -qF -- "$1"; then echo yes; else echo no; fi; }
finish() {
	kill $PID $LPID 2>/dev/null
	wait $PID $LPID 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
trap finish EXIT

# The listener keeps the event and the text of each call, one a line.
cat >"$DIR/listener.py" <<'END'
import http.server, json, sys
folder, port = sys.argv[1], int(sys.argv[2])
class Hears(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))))
        with open(folder + "/heard", "a") as f:
            f.write(body["event"] + " " + body["text"] + "\n")
        self.send_response(200)
        self.end_headers()
    def log_message(self, *a):
        pass
http.server.HTTPServer(("127.0.0.1", port), Hears).serve_forever()
END
: >"$DIR/heard"
python3 "$DIR/listener.py" "$DIR" $HEARS &
LPID=$!
mkdir -m 700 "$DIR/hooks"
(umask 077; printf 'http://127.0.0.1:%s/in\n' $HEARS >"$DIR/hooks/program")
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" --webhook-secrets "$DIR/hooks" >"$DIR/portal.out" 2>&1 &
PID=$!
for _ in $(seq 1 60); do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done

code -c "$DIR/token" --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
C0=$(curl -s --max-time 20 -b "$DIR/token" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
for who in erin:admin bo:viewer; do
	curl -s --max-time 20 -b "$DIR/token" -d "csrf=$C0" -d "name=${who%:*}" -d "role=${who#*:}" -d "password=${who%:*}-password-12345" -o /dev/null $URL/accounts
done
enter() { # jar, name -> the CSRF value of the session
	code -c "$1" -d "name=$2" -d "token=$2-password-12345" $URL/login >/dev/null
	curl -s --max-time 20 -b "$1" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1
}
CSRF=$(enter "$JAR" erin)
BO=$(enter "$DIR/bo" bo)
post() { path=$1; shift; code -b "$JAR" -d "csrf=$CSRF" "$@" "$URL$path"; }
enroll() {
	T=$(curl -s --max-time 20 -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
	curl -s --max-time 20 -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'
}
# agent device path body
agent() { curl -s --max-time 20 -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$3" "$URL$2"; }
WEB=$(enroll web-01)
HEAD='"os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"]'
UPDATE='{"provider":"apt","name":"acme-tls","current":"1","target":"2","security":true,"severity":"critical"}'
agent "$WEB" /api/v1/report "{\"hostname\":\"web-01\",$HEAD,\"updates\":[$UPDATE]}" >/dev/null

echo "1. who is told of a job"
check "a webhook is added that is told of nothing about jobs" "$(post /settings/webhooks -d name=Program -d file=program -d form=json -d event=signin.paused)" 303
HOOK=$(get /settings/webhooks | sed -n 's/.*data-webhook="\([0-9a-f]*\)".*/\1/p' | head -1)
NIGHTLY=$(curl -s --max-time 20 -b "$JAR" -o /dev/null -w '%{redirect_url}' -d "csrf=$CSRF" -d title=nightly -d "device=${WEB%.*}" -d mode=none -d when=now -d reboot=never -d "tell_webhook=$HOOK" $URL/jobs)
NIGHTLY=${NIGHTLY##*/}
TASK=$(agent "$WEB" /api/v1/poll '{"caps":{"root":true}}' | sed -n 's/.*"id":"\([0-9a-f]*\)".*/\1/p' | head -1)
agent "$WEB" /api/v1/result "{\"id\":\"$TASK\",\"state\":\"done\",\"results\":[]}" >/dev/null
for _ in $(seq 1 30); do [ "$(wc -l <"$DIR/heard")" -ge 2 ] && break; sleep 1; done
check "it was told of the start" "$(grep -c '^job.started Job "nightly" started on 1 device\.' "$DIR/heard")" 1
check "and of the end" "$(grep -c '^job.finished Job "nightly" finished on 1 device: 1 succeeded, 0 failed, 0 never answered\.' "$DIR/heard")" 1
check "the job's page says who is told" "$(get "/jobs/$NIGHTLY" | has '<span class="label">Program</span>')" yes

echo "2. a goal with a date"
check "a goal is set" "$(post /reports/goals -d name=March -d what=critical -d due=2099-03-01)" 303
check "the page says how far along it is" "$(get /reports | has '0 of 1 devices are clear (0%), 1 to go')" yes
GOAL=$(get /reports | sed -n 's/.*data-goal="\([0-9a-f]*\)".*/\1/p' | head -1)
check "the count leads to the devices" "$(get "/?of=goal:$GOAL" | has 'web-01')" yes
check "a day that is none is refused" "$(post /reports/goals -d name=X -d what=critical -d due=March)" 400
check "it is removed" "$(post "/reports/goals/$GOAL/delete")" 303

echo "3. a device list"
printf 'name,tags\nweb-01,edge\nnew-01,edge\noops\n' >"$DIR/list.csv"
PAGE=$(curl -s --max-time 20 -b "$JAR" -F "csrf=$CSRF" -F "file=@$DIR/list.csv" $URL/tags/from-file)
check "it says what would change" "$(printf %s "$PAGE" | has 'What would change')" yes
check "and which line it cannot read" "$(printf %s "$PAGE" | has 'line 4: it names no tag for oops')" yes
check "and changes nothing" "$(get /tags | has '>edge<')" no
check "applied" "$(curl -s --max-time 20 -b "$JAR" --data-urlencode "csrf=$CSRF" --data-urlencode "list@$DIR/list.csv" -d apply=1 $URL/tags/from-file | has 'Done: 2 devices')" yes
check "the device that is there has the tag" "$(get "/devices/${WEB%.*}" | has 'edge')" yes
NEW=$(enroll new-01)
check "and the one that enrolls later gets it" "$(get "/devices/${NEW%.*}" | has 'edge')" yes

echo "4. a co-owner"
job() { # title, hour -> the new job's ID
	to=$(curl -s --max-time 20 -b "$JAR" -o /dev/null -w '%{redirect_url}' -d "csrf=$CSRF" -d "title=$1" -d "device=${WEB%.*}" -d mode=none -d when=recurring -d "cron=0 $2 * * 0" -d reboot=never $URL/jobs)
	echo "${to##*/}"
}
ONE=$(job weekly 3) TWO=$(job other 4)
as_bo() { code -b "$DIR/bo" -d "csrf=$BO" "$URL$1"; }
check "before being named, refused" "$(as_bo "/jobs/$ONE/disable")" 403
check "named" "$(post "/jobs/$ONE/people" -d co_owner=bo)" 303
check "turns it off" "$(as_bo "/jobs/$ONE/disable")" 303
check "but not the other one" "$(as_bo "/jobs/$TWO/disable")" 403
check "nor deletes it" "$(as_bo "/jobs/$ONE/delete")" 403

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
