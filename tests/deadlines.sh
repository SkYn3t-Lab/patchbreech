#!/bin/sh
# End-to-end test of deadlines for security fixes and the Patching times page.
#
#   sh tests/deadlines.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), joins two
# made-up devices and checks:
#
#   1. with no deadline the page says so, and the counts begin at nothing
#   2. the deadlines under Settings, and a tag's importance and deadlines,
#      by its form and by the API's command
#   3. a fix that waits is counted under its urgency and importance, one that
#      is installed counts as in time, and one whose scan failed is not
#      taken for installed
#   4. the spreadsheet, the API, the command and the number for monitoring
#      say the same
#   5. the counts are there after the portal is started again
#   6. a hold with a day to be looked at again, which the Dashboard asks for
#      once it has come
#
# Needs curl and python3. Installs nothing.
set -u
PB=${1:?usage: deadlines.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${DEADLINES_TEST_PORT:-18630}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/erin
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
get() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
count() { grep -oF "$1" | wc -l | tr -d ' '; }
finish() {
	kill "$PID" 2>/dev/null
	wait "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
up() {
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in $(seq 1 60); do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
up
trap finish EXIT
code -c "$DIR/token" --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
C0=$(curl -s -b "$DIR/token" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$DIR/token" -d "csrf=$C0" -d name=erin -d role=admin -d password=erin-password-12345 -o /dev/null $URL/accounts
code -c "$JAR" -d name=erin -d token=erin-password-12345 $URL/login >/dev/null
CSRF=$(get /settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
post() { path=$1; shift; code -b "$JAR" -d "csrf=$CSRF" "$@" "$URL$path"; }
token() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
enroll() { T=$(token); curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }
# cell urgency importance field -> what the API says of that cell
cell() {
	curl -s --max-time 20 -H "Authorization: Bearer $KEY" "$URL/api/v2/patching-times" | python3 -c '
import json, sys
cells = [c for c in json.load(sys.stdin)["cells"] if c["urgency"] == sys.argv[1] and c["importance"] == sys.argv[2]]
print(cells[0].get(sys.argv[3], "none") if cells else "no cell")' "$1" "$2" "$3"
}

echo "1. with no deadline"
check "the page says that none is set" "$(get /patching-times | count 'id="nodeadline"')" 1
check "the menu has it under Patches" "$(get /patches | count '<a href="/patching-times"')" 1

echo "2. deadlines, and what a tag says"
KEY=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d label=times -d ends=never -d where=all -d p_overview=read -d p_tags=write -d p_settings=write $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1)
[ -n "$KEY" ] || { echo "  FAIL  no key was made"; fails=$((fails + 1)); }
(umask 077; printf '%s\n' "$KEY" >"$DIR/key")
cli() { "$PB" api "$@" --portal "$URL" --api-key-file "$DIR/key" 2>&1; }
check "fourteen days for one rated critical" "$(cli change-setting --key due_critical_days --value 14 | grep -c '"14"')" 1
check "the page no longer says that none is set" "$(get /patching-times | count 'id="nodeadline"')" 0
check "a tag is made" "$(post /tags -d name=shop)" 303
check "its devices are of high importance and have seven days" "$(post /tags/shop/plan -d importance=high -d days_critical=7)" 303
check "the Tags page says so" "$(get /tags | count 'high importance, critical within 7 days')" 1
check "the command adds a deadline and leaves the rest" "$(cli plan-tag --name shop --days-high 20 | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["importance"], d["days_critical"], d["days_high"])')" "high 7 20"
check "an importance nobody knows is refused" "$(post /tags/shop/plan -d importance=vital)" 400

echo "3. what waits and what is installed"
WEB=$(enroll web-01) BOX=$(enroll box-01)
check "the first device carries the tag" "$(post "/devices/${WEB%.*}/tags" -d tag=shop)" 303
TLS='{"provider":"apt","name":"acme-tls","current":"3.0.1","target":"3.0.2","security":true,"severity":"critical"}'
SNAP='{"provider":"snap","name":"acme-box","current":"1","target":"2","security":true,"severity":"critical"}'
HEAD='"os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt","snap"]'
report "$WEB" "{\"hostname\":\"web-01\",$HEAD,\"updates\":[$TLS,$SNAP]}" >/dev/null
report "$BOX" "{\"hostname\":\"box-01\",$HEAD,\"updates\":[$TLS]}" >/dev/null
check "two wait on the important device" "$(cell critical high open)" 2
check "one waits on the other, which is moderate" "$(cell critical moderate open)" 1
check "none has a share yet" "$(cell critical high by_deadline_percent)" none
report "$WEB" "{\"hostname\":\"web-01\",$HEAD,\"errors\":{\"snap\":\"no answer\"},\"updates\":[]}" >/dev/null
check "one is in, by its deadline" "$(cell critical high fixed) $(cell critical high by_deadline_percent)" "1 100"
check "the one that could not be checked still waits" "$(cell critical high open)" 1
report "$WEB" "{\"hostname\":\"web-01\",$HEAD,\"updates\":[]}" >/dev/null
check "and is in once its scan works again" "$(cell critical high fixed) $(cell critical high open)" "2 0"

echo "4. the same everywhere"
check "the page" "$(get /patching-times | count '<strong>100.0 %</strong> by the deadline')" 1
check "the spreadsheet" "$(get /patching-times.csv | grep -c '^critical,high,2,100.0,')" 1
check "for the devices with the tag alone" "$(get '/patching-times.csv?tag=shop' | grep -c moderate)" 0
check "the command" "$(cli patching-times --days 30 | grep -c '"urgency": *"critical"')" 2
check "the number for monitoring" "$(curl -s -H "Authorization: Bearer $KEY" $URL/api/v2/metrics | grep '^patchbreech_security_fixes_past_deadline')" "patchbreech_security_fixes_past_deadline 0"
check "too many days are refused" "$(code -H "Authorization: Bearer $KEY" "$URL/api/v2/patching-times?days=1000")" 400

echo "5. after a start"
kill "$PID"; wait "$PID" 2>/dev/null
up
check "what was installed is still counted" "$(cell critical high fixed) $(cell critical moderate open)" "2 1"

echo "6. a hold to be looked at again"
CSRF=$(get /settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "a hold for the future" "$(post /settings/held -d 'pattern=acme-tls' -d 'why=the vendor is asked' -d review=2099-01-31)" 303
check "the Dashboard does not ask yet" "$(get /dashboard | count 'to be looked at again')" 0
HID=$(get /held | sed -n 's|.*action="/settings/held/\([0-9a-f]*\)/change".*|\1|p' | head -1)
check "its day is moved to one that has come" "$(cli change-hold --id "$HID" --review 2026-01-31 | grep -c '"review": *"2026-01-31"')" 1
check "the Dashboard asks for it" "$(get /dashboard | count 'to be looked at again')" 1
check "and it still holds" "$(get /held | count 'acme-tls</span>')" 1

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
