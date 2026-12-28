#!/bin/sh
# End-to-end test of the Not covered page: every pending update that nothing
# will install, and why.
#
#   sh tests/gaps.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), joins three
# made-up devices and checks:
#
#   1. with no policy, everything pending is listed as on a device no policy
#      covers, and the Dashboard page counts the devices
#   2. with a policy for security fixes on one device: its fixes are gone
#      from the page, what it leaves is listed as taken by no policy, what
#      is held back as not installable, and each count leads to its devices
#   3. the device's own page says why the policy leaves an update
#   4. the reasons as filters, the search, the spreadsheet and the API
#   5. a policy that takes everything on the rest leaves only the two lines
#      of the first device, and a policy switched off counts for nothing
#   6. a program put on a machine by hand, which a scan reports as software
#      of the kind "file", is listed last as known to no package manager,
#      with its device, and counts for no device with an update
#   7. a program on Windows that winget matched to none of its sources is
#      listed the same way, and one it matched is not
#
# Needs curl and python3. Installs nothing.
set -u
PB=${1:?usage: gaps.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${GAPS_TEST_PORT:-18610}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/erin
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
get() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
count() { grep -o "$1" | wc -l | tr -d ' '; }
finish() {
	kill "$PID" 2>/dev/null
	wait "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.out" 2>&1 &
PID=$!
trap finish EXIT
for _ in $(seq 1 60); do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
code -c "$DIR/token" --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
C0=$(curl -s -b "$DIR/token" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$DIR/token" -d "csrf=$C0" -d name=erin -d role=admin -d password=erin-password-12345 -o /dev/null $URL/accounts
code -c "$JAR" -d name=erin -d token=erin-password-12345 $URL/login >/dev/null
CSRF=$(get /settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
post() { path=$1; shift; code -b "$JAR" -d "csrf=$CSRF" "$@" "$URL$path"; }
token() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
enroll() { T=$(token); curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }
lines() { get "$1" | sed -n 's/.*<h1>Not covered<\/h1><span class="count">\([0-9]*\)<.*/\1/p'; }

echo "1. with no policy, everything pending is on a device no policy covers"
check "the page opens, and says that nothing is left out" "$(get /not-covered | count '<h2>Nothing is left out</h2>')" 1
check "the menu has it under Patches" "$(get /patches | count '<a href="/not-covered"[^>]*>Not covered</a>')" 1
WEB=$(enroll web-01) DB=$(enroll db-01) FINE=$(enroll fine-01)
check "a device reports two fixes, two other updates and one held back" "$(report "$WEB" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt","container"],"updates":[
 {"provider":"apt","name":"acme-tls","current":"3.0.1","target":"3.0.2","security":true},
 {"provider":"apt","name":"acme-fetch","current":"8.5","target":"8.6","security":true},
 {"provider":"apt","name":"acme-media-server","current":"1.41","target":"1.42"},
 {"provider":"apt","name":"linux-image-generic","current":"6.8.0-60","target":"6.8.0-61"},
 {"provider":"apt","name":"acme-boot","current":"1","target":"2","blocked":"kept back: installing it would add or remove other packages"},
 {"provider":"container","name":"proxy","current":"example/proxy:stable (5e1bcd7a9c10)","blocked":"pinned by digest; the pin has to be moved by hand"}]}')" 200
check "a second reports one of those fixes, and the same other update" "$(report "$DB" '{"hostname":"db-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"acme-tls","current":"3.0.1","target":"3.0.2","security":true},
 {"provider":"apt","name":"acme-media-server","current":"1.41","target":"1.42"}]}')" 200
check "a third has nothing pending" "$(report "$FINE" '{"hostname":"fine-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"],"updates":[]}')" 200
page=$(get /not-covered)
check "six lines: four updates with no policy, and two that cannot be installed" "$(lines /not-covered)" 6
check "the reasons are counted" "$(echo "$page" | count 'On a device no policy covers <span class="count">4</span>\|Taken by no policy on its device <span class="count">0</span>\|Cannot be installed automatically <span class="count">2</span>')" 3
check "it says on how many devices, against how many policies" "$(echo "$page" | count 'The pending updates among these wait on 2 devices, measured against the 0 policies that are switched on.')" 1
check "an update on two devices says so, and leads to them" "$(echo "$page" | count 'href="/?of=gap:no-policy|apt|acme-tls|3.0.2">2 devices</a>')" 1
check "the Dashboard page counts the two devices, and leads to the page" "$(get /dashboard | count 'href="/not-covered"><strong>2</strong><span>with an update that nothing installs</span>')" 1

echo "2. a policy for security fixes on one device"
check "the policy is made" "$(post /jobs -d policy=1 -d title=Fixes -d "device=${WEB%.*}" -d mode=security -d 'cron=0 3 * * *' -d reboot=never -d min_age=7)" 303
page=$(get /not-covered)
check "its two fixes are covered, though the policy waits a week: the one only this device had is gone" "$(echo "$page" | count '<strong>acme-fetch</strong>')" 0
check "six lines are left: two the policy leaves, two for the other device, two that cannot be installed" "$(lines /not-covered)" 6
check "the fix is still listed for the device without a policy" "$(echo "$page" | count 'href="/?of=gap:no-policy|apt|acme-tls|3.0.2">1 device</a>')" 1
check "what the policy leaves is listed as taken by no policy" "$(echo "$page" | count 'href="/?of=gap:passed|apt|acme-media-server|1.42">1 device</a>\|href="/?of=gap:passed|apt|linux-image-generic|6.8.0-61">1 device</a>')" 2
check "and the same update on the other device as on a device no policy covers" "$(echo "$page" | count 'href="/?of=gap:no-policy|apt|acme-media-server|1.42">1 device</a>')" 1
check "what is held back says what the machine says" "$(echo "$page" | count 'Cannot be installed automatically: kept back: installing it would add or remove other packages\|Cannot be installed automatically: pinned by digest; the pin has to be moved by hand')" 2
check "the security fix comes first" "$(echo "$page" | grep -o '<strong>acme-[a-z-]*</strong>' | head -1)" "<strong>acme-tls</strong>"
of=$(get '/?of=gap:passed%7Capt%7Cacme-media-server%7C1.42')
check "a count leads to its device and no other" "$(echo "$of" | count 'href="/devices/[0-9a-f]*">web-01</a>') $(echo "$of" | count 'href="/devices/[0-9a-f]*">')" "1 1"
check "and the Devices page says what it shows" "$(echo "$of" | count 'where nothing installs acme-media-server 1.42')" 1
of=$(get '/?of=gap:no-policy%7Capt%7Cacme-media-server%7C1.42')
check "the same update for the other reason leads to the other device" "$(echo "$of" | count 'href="/devices/[0-9a-f]*">db-01</a>') $(echo "$of" | count 'href="/devices/[0-9a-f]*">')" "1 1"

echo "3. the device's own page says why"
dev=$(get "/devices/${WEB%.*}")
check "beside the update the policy leaves, why it leaves it" "$(echo "$dev" | count 'title="Fixes: it installs security fixes only, and this is not marked as one.">no policy installs it</span>')" 2
check "and beside nothing else" "$(echo "$dev" | count 'no policy installs it')" 2
check "a device with no policy says that beside each update" "$(get "/devices/${DB%.*}" | count 'title="no policy covers this device">no policy installs it</span>')" 2

echo "4. filters, search, spreadsheet and API"
check "one reason" "$(lines '/not-covered?why=passed')" 2
check "a name, in any case" "$(lines '/not-covered?q=MEDIA')" 2
check "both" "$(lines '/not-covered?why=no-policy&q=media')" 1
check "a reason nobody knows is every reason" "$(lines '/not-covered?why=whatever')" 6
sheet=$(get /not-covered.csv)
check "the spreadsheet has every line under its heading" "$(echo "$sheet" | wc -l | tr -d ' ') $(echo "$sheet" | head -1)" "7 why,type,update,version,security fix,devices,pending since,what blocks it"
check "a line of it" "$(echo "$sheet" | count "^taken by no policy on its device,apt,acme-media-server,1.42,no,1,$(date -u +%Y-%m-%d),")" 1
check "and of one reason alone" "$(get '/not-covered.csv?why=blocked' | wc -l | tr -d ' ')" 3
check "the spreadsheet needs a session" "$(code $URL/not-covered.csv)" 303
KEY=$(curl -s -b "$JAR" -d "csrf=$CSRF" --data-urlencode "label=a script" -d ends=never -d where=all -d p_devices=read -d p_overview=read -d p_inventory=read $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1)
api() { curl -s --max-time 20 -H "Authorization: Bearer $KEY" "$URL/api/v2$1"; }
js() { python3 -I -c 'import json,sys; d=json.load(sys.stdin); print(eval(sys.argv[1]))' "$1"; }
check "the API gives the lines" "$(api /not-covered | js 'len(d)')" 6
check "each with why, on how many devices and since when" "$(api '/not-covered?why=passed&name=media' | js 'd[0]["why"] + " " + d[0]["type"] + " " + d[0]["name"] + " " + d[0]["version"] + " " + str(d[0]["devices"]) + " " + str(d[0]["security_fix"]) + " " + d[0]["pending_since"][:10]')" "passed apt acme-media-server 1.42 1 False $(date -u +%Y-%m-%d)"
check "what blocks one that cannot be installed" "$(api '/not-covered?why=blocked&name=proxy' | js 'd[0]["blocked"]')" "pinned by digest; the pin has to be moved by hand"
check "a reason nobody knows is refused" "$(code -H "Authorization: Bearer $KEY" "$URL/api/v2/not-covered?why=whatever")" 400
check "the overview counts the devices" "$(api /overview | js 'd["with_updates_nothing_installs"]')" 2

echo "5. a policy that takes everything, and one switched off"
check "a policy for everything on the second device" "$(post /jobs -d policy=1 -d title=Everything -d "device=${DB%.*}" -d mode=all -d 'cron=0 4 * * *' -d reboot=if-required -d min_age=0)" 303
check "leaves the first device's two, and what cannot be installed" "$(lines /not-covered)" 4
check "on one device now" "$(get /dashboard | count 'href="/not-covered"><strong>1</strong><span>with an update that nothing installs</span>')" 1
P=$(get /policies | sed -n 's/.*href="\/jobs\/\([0-9a-f]*\)"[^>]*>Everything<.*/\1/p' | head -1)
check "the policy is switched off" "$(post "/jobs/$P/disable")" 303
check "and its device's updates are listed again" "$(lines /not-covered)" 6

echo "6. what no package manager knows of"
check "the device with nothing pending reports a program put there by hand" "$(report "$FINE" '{"hostname":"fine-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"],"updates":[],
 "software":[{"kind":"apt","name":"acme-tls","version":"3.0.2"},{"kind":"file","name":"/usr/local/bin/acme-cluster","version":"changed 2025-03-02"}]}')" 200
check "and so does the first device" "$(report "$WEB" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"acme-media-server","current":"1.41","target":"1.42"}],
 "software":[{"kind":"file","name":"/usr/local/bin/acme-cluster","version":"changed 2024-11-30"},{"kind":"file","name":"/opt/acme-agent","version":"changed 2026-01-05"}]}')" 200
page=$(get /not-covered)
check "the page has the two, each on its devices" "$(echo "$page" | count '<strong>/usr/local/bin/acme-cluster</strong>\|<strong>/opt/acme-agent</strong>\|bin%2facme-cluster|">2 devices</a>\|%2fopt%2facme-agent|">1 device</a>')" 4
check "with why" "$(echo "$page" | count 'No package manager knows of it: it was put there by hand, and nothing can say whether a newer one exists.')" 2
check "they are counted as a reason of their own" "$(echo "$page" | count 'Known to no package manager <span class="count">2</span>')" 1
check "and come after every update" "$(echo "$page" | grep -o '<strong>[^<]*</strong>' | tail -2 | tr '\n' ' ')" "<strong>/usr/local/bin/acme-cluster</strong> <strong>/opt/acme-agent</strong> "
of=$(get '/?of=gap:unknown%7Cfile%7C/usr/local/bin/acme-cluster%7C')
check "the count leads to the two devices" "$(echo "$of" | count 'href="/devices/[0-9a-f]*">web-01</a>\|href="/devices/[0-9a-f]*">fine-01</a>') $(echo "$of" | count 'href="/devices/[0-9a-f]*">')" "2 2"
check "the device with nothing pending is not counted as one with an update" "$(get /dashboard | count 'href="/not-covered"><strong>2</strong><span>with an update that nothing installs</span>')" 1
check "the API has them, by their reason" "$(api '/not-covered?why=unknown' | js '" ".join(x["type"] + ":" + x["name"] + ":" + str(x["devices"]) for x in d)')" "file:/usr/local/bin/acme-cluster:2 file:/opt/acme-agent:1"
check "the Software page lists a file as software, with the day it was changed" "$(get '/inventory/software?q=acme-agent' | count '<strong>/opt/acme-agent</strong>')" 1

echo "7. a program no source knows"
DESK=$(enroll desk-01)
check "a Windows device reports one program winget knows and one it does not" "$(report "$DESK" '{"hostname":"desk-01","os":"windows","arch":"amd64","agent":"1","interval":3600,"providers":["winget"],"updates":[],
 "software":[{"kind":"windows","name":"Acme Backup Agent","version":"4.2.0","no_source":true},{"kind":"windows","name":"Example Terminal","version":"1.25"}]}')" 200
page=$(get /not-covered)
check "the one it does not know is listed, with why" "$(echo "$page" | count '<strong>Acme Backup Agent</strong>\|winget matched it to none of its sources, so nothing can say whether a newer one exists.\|Acme%20Backup%20Agent|">1 device</a>')" 3
check "the one it knows is not" "$(echo "$page" | count 'Example Terminal')" 0
check "three things are known to no package manager now" "$(echo "$page" | count 'Known to no package manager <span class="count">3</span>')" 1
of=$(get '/?of=gap:unknown%7Cwindows%7CAcme%20Backup%20Agent%7C')
check "the count leads to that device" "$(echo "$of" | count 'href="/devices/[0-9a-f]*">desk-01</a>') $(echo "$of" | count 'href="/devices/[0-9a-f]*">')" "1 1"
check "the API has it, as software of Windows" "$(api '/not-covered?why=unknown&name=backup' | js '" ".join(x["type"] + ":" + x["name"] + ":" + str(x["devices"]) for x in d)')" "windows:Acme Backup Agent:1"
check "and says so of the device's software" "$(api "/devices/${DESK%.*}/software" | js '" ".join(x["name"] for x in d if x.get("no_source"))')" "Acme Backup Agent"
check "it still counts for no device with an update" "$(get /dashboard | count 'href="/not-covered"><strong>2</strong><span>with an update that nothing installs</span>')" 1
check "the portal's log has no error" "$(grep -c 'level=error' "$DIR/portal.out")" 0

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
