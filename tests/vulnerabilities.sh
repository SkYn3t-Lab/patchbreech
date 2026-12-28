#!/bin/sh
# End-to-end test of the vulnerability view: what pending updates fix.
#
#   sh tests/vulnerabilities.sh /path/to/patchbreech [real]
#
# The list of vulnerabilities known to be exploited is one this test makes and
# serves. With "real" the portal then fetches CISA's own as well.
#
# Starts a portal on a loopback port with a throwaway data directory, joins
# three made-up devices whose reports say what their pending updates fix,
# and checks the Vulnerabilities page, its filters and spreadsheet, the
# device page, the overview and the API. Installs nothing.
set -u
PB=${1:?usage: vulnerabilities.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${VULNS_TEST_PORT:-18507}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
SERVER=""
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
get() { curl -s --max-time 10 -b "$JAR" "$URL$1"; }
count() { grep -o "$1" | wc -l | tr -d ' '; }
finish() {
	kill "$PID" $SERVER 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}

start() { # the list of exploited vulnerabilities, or nothing for CISA's
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" ${1:+--exploited-list "$1"} --epss-scores "${EPSS:-none}" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
trap finish EXIT
start none
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(get /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() { curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }
rows() { count 'href="https://www.cve.org/CVERecord?id=CVE-'; }

echo "1. nothing known yet"
check "the page opens" "$(code -b "$JAR" $URL/vulnerabilities)" 200
check "and says nothing is stated" "$(get /vulnerabilities | count 'No pending update says it fixes')" 1
check "Patches has it as a tab" "$(get /patches | count '<a href="/vulnerabilities">Vulnerabilities</a>')" 1

echo "2. three devices report what their updates fix"
A=$(join web-01)
B=$(join db-01)
C=$(join edge-01)
check "one with a critical and a moderate fix" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.30.0","interval":3600,"providers":["dnf"],"updates":[
 {"provider":"dnf","name":"openssl-libs.x86_64","current":"1:3.0.7-27.el9","target":"1:3.2.2-6.el9_5","security":true,"cves":["CVE-2024-5535","CVE-2024-6119"],"severity":"critical"},
 {"provider":"dnf","name":"curl.x86_64","current":"7.76.1-29.el9","target":"7.76.1-31.el9","security":true,"cves":["CVE-2024-2398"],"severity":"moderate"},
 {"provider":"dnf","name":"tzdata.noarch","current":"2024a-1.el9","target":"2026a-1.el9"}]}')" 200
check "one sharing a vulnerability, rated lower by its own publisher" "$(report "$B" '{"hostname":"db-01","os":"linux","arch":"amd64","agent":"0.30.0","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"libssl3","current":"3.0.13-0ubuntu3.4","target":"3.0.13-0ubuntu3.6","security":true,"cves":["CVE-2024-6119","CVE-2024-9143"]},
 {"provider":"apt","name":"openssh-server","current":"1:9.6p1-3ubuntu13.5","target":"1:9.6p1-3ubuntu13.11","security":true}]}')" 200
check "one with nothing stated" "$(report "$C" '{"hostname":"edge-01","os":"linux","arch":"amd64","agent":"0.30.0","interval":3600,"providers":["apk"],"updates":[
 {"provider":"apk","name":"busybox","current":"1.36.1-r28","target":"1.36.1-r31"}]}')" 200
AID=${A%.*}
BID=${B%.*}
page=$(get /vulnerabilities)
check "four different vulnerabilities are listed" "$(echo "$page" | rows)" 4
check "the totals say so" "$(echo "$page" | count '4 in all, fixed by 3 pending updates on 2 devices')" 1
check "the worst rated comes first" "$(echo "$page" | grep -o 'CVERecord?id=CVE-[0-9-]*' | head -1)" 'CVERecord?id=CVE-2024-6119'
check "one on two devices counts both, and names neither" "$(echo "$page" | grep -A3 'id=CVE-2024-6119"' | count '<a href="/?of=cve:CVE-2024-6119">2 devices</a>\|>web-01</a>\|>db-01</a>')" 1
of=$(get '/?of=cve:CVE-2024-6119')
check "the count leads to those two devices on the Devices page" "$(echo "$of" | grep -c '<td class="name"><a href="/devices/') $(echo "$of" | count '>web-01</a></td>\|>db-01</a></td>')" "2 2"
check "which says which devices they are" "$(echo "$of" | count '<span class="chip on">waiting for a fix of CVE-2024-6119</span>')" 1
check "and its spreadsheet holds the same two" "$(get '/devices.csv?of=cve:CVE-2024-6119' | grep -c '^web-01,\|^db-01,')" 2
check "a vulnerability nothing waits for leads to no device" "$(get '/?of=cve:CVE-1999-0001' | grep -c '<td class="name"><a href="/devices/')" 0
check "and keeps the worst rating any publisher gave" "$(echo "$page" | grep -A1 'id=CVE-2024-6119"' | count 'rated-critical')" 1
check "it names the updates that fix it" "$(echo "$page" | grep -A2 'id=CVE-2024-6119"' | count 'libssl3, openssl-libs.x86_64')" 1
check "one nobody rated says so" "$(echo "$page" | grep -A1 'id=CVE-2024-9143"' | count 'not rated')" 1
check "the security fix that states nothing is counted, not listed" "$(echo "$page" | count '1 pending security fix does not say')" 1

echo "3. filters"
check "by rating" "$(get '/vulnerabilities?rated=critical' | rows)" 2
check "not rated is a rating to choose" "$(get '/vulnerabilities?rated=not+rated' | rows)" 1
check "by device" "$(get "/vulnerabilities?device=$BID" | rows)" 2
check "by device, only that device is named" "$(get "/vulnerabilities?device=$BID" | count '>web-01</a>')" 0
check "by number" "$(get '/vulnerabilities?q=cve-2024-2398' | rows)" 1
check "by the name of an update" "$(get '/vulnerabilities?q=libssl' | rows)" 2
check "a search that finds nothing says so" "$(get '/vulnerabilities?q=zzzz' | count 'Nothing matches')" 1
check "a device that is not one shows nothing" "$(get '/vulnerabilities?device=../../portal' | rows)" 0

echo "4. the other pages"
dev=$(get /devices/$AID)
check "the device page says what an update fixes" "$(echo "$dev" | count 'fixes 2 vulnerabilities, critical')" 1
check "and one with a single fix reads right" "$(echo "$dev" | count 'fixes 1 vulnerability, moderate')" 1
check "an update that states nothing has no such label" "$(echo "$dev" | grep -A6 '<strong>tzdata.noarch</strong>' | count 'fixes ')" 0
check "the overview counts them" "$(get /dashboard | grep -B1 'published vulnerabilities with a fix waiting' | count '<strong>4</strong>')" 1

echo "5. the spreadsheet"
sheet=$(get /vulnerabilities.csv)
check "a line for each vulnerability on each device in each update" "$(echo "$sheet" | grep -c '^CVE-')" 5
check "with the device, the update and its versions" "$(echo "$sheet" | grep -c '^CVE-2024-2398,moderate,web-01,dnf,curl.x86_64,7.76.1-29.el9,7.76.1-31.el9,')" 1
check "an unrated one says so" "$(echo "$sheet" | grep -c '^CVE-2024-9143,not rated,db-01,apt,libssl3,')" 1

echo "6. the API, and who may look"
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=vera -d role=viewer -d password=viewer-password-123 -o /dev/null $URL/accounts
code -c "$DIR/vera" -d name=vera -d token=viewer-password-123 $URL/login >/dev/null
VCSRF=$(curl -s -b "$DIR/vera" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
KEY=$(curl -s -b "$DIR/vera" -d "csrf=$VCSRF" -d label=report -d ends=never -d where=all -d p_vulnerabilities=read -d p_devices=read $URL/account/keys | grep -o 'pb_[0-9a-f]*_[0-9a-f]*' | head -1)
# The API's answers are indented; the spaces and line ends are taken out.
api() { curl -s --max-time 10 -H "Authorization: Bearer $KEY" "$URL/api/v2$1" | tr -d ' \n'; }
check "a key was made" "$([ -n "$KEY" ] && echo yes)" yes
check "the API lists them" "$(api /vulnerabilities | count '"id":"CVE-')" 4
check "with the rating and the devices" "$(api '/vulnerabilities?rated=critical' | count '"rated":"critical"')" 2
check "a device's updates say what they fix" "$(api /devices/$AID | count '"fixes":\["CVE-2024-5535","CVE-2024-6119"\]')" 1
check "without a key the API refuses" "$(code $URL/api/v2/vulnerabilities)" 401
check "the pages need a session" "$(code $URL/vulnerabilities)$(code $URL/vulnerabilities.csv)" 303303
check "a viewer may read both" "$(code -b "$DIR/vera" $URL/vulnerabilities)$(code -b "$DIR/vera" $URL/vulnerabilities.csv)" 200200

echo "7. installing clears it"
check "a later report without the update" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.30.0","interval":3600,"providers":["dnf"],"updates":[]}')" 200
check "leaves only what the other device waits for" "$(get /vulnerabilities | rows)" 2
check "and the shared one is no longer rated by the publisher that is gone" "$(get /vulnerabilities | count 'rated-critical')" 0

echo "8. the ones attackers are known to use"
marks() { get "$1" | count '>exploited in the wild</span>'; }
check "with no list nothing is marked" "$(marks /vulnerabilities)" 0
mkdir "$DIR/served"
python3 -c 'import json; print(json.dumps({"vulnerabilities": [{"cveID": "CVE-2024-9143"}] + [{"cveID": "CVE-1999-%d" % n} for n in range(1000, 2200)]}))' >"$DIR/served/known.json"
python3 -m http.server --bind 127.0.0.1 --directory "$DIR/served" $((PORT + 1)) >"$DIR/served.out" 2>&1 &
SERVER=$!
# The portal asks once when it starts and then not for an hour, so the list has
# to be there first. HEAD, because the GETs are counted below.
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code -I "http://127.0.0.1:$((PORT + 1))/known.json")" = 200 ] && break
	sleep 0.3
done
kill "$PID"
wait "$PID" 2>/dev/null
start "http://127.0.0.1:$((PORT + 1))/known.json"
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(marks /vulnerabilities)" != 0 ] && break
	sleep 0.5
done
check "the one on the list is marked, and no other" "$(marks /vulnerabilities)" 1
check "it comes first, over the ones with a rating" "$(get /vulnerabilities | grep -o 'CVERecord?id=CVE-[0-9-]*' | head -1)" 'CVERecord?id=CVE-2024-9143'
check "the filter leaves it alone" "$(get '/vulnerabilities?rated=exploited' | rows)" 1
check "the update that fixes it is marked on the Patches page" "$(get /patches | grep -B1 -A1 'libssl3' | count 'exploited in the wild')" 1
check "and on the device's own" "$(marks /devices/$BID)" 1
check "the spreadsheet says so" "$(get /vulnerabilities.csv | grep '^CVE-2024-9143,' | grep -c ',yes,')" 1
check "and the API" "$(api '/vulnerabilities?rated=exploited' | count '"id":"CVE-2024-9143","exploited":true')" 1
check "which names it on the device" "$(api /devices/$BID | count '"exploited":\["CVE-2024-9143"\]')" 1
check "the list alone was asked for, and nothing said of a device" "$(grep -c '"GET /known.json HTTP' "$DIR/served.out") $(grep -c 'GET' "$DIR/served.out")" "1 1"

echo "9. how likely each is to be attacked"
check "with no scores the page has no such column" "$(get /vulnerabilities | count '>Likelihood<')" 0
IDS=$(get /vulnerabilities | grep -o 'CVERecord?id=CVE-[0-9-]*' | sed 's/.*id=//' | sort -u)
LAST=$(get /vulnerabilities | grep -o 'CVERecord?id=CVE-[0-9-]*' | sed 's/.*id=//' | tail -1)
python3 - "$DIR/served/scores.csv.gz" "$LAST" $IDS <<'SCORES'
import gzip, sys
out, last, ids = sys.argv[1], sys.argv[2], sys.argv[3:]
rows = {"CVE-1998-%d" % n: 0.001 for n in range(1000, 102000)}
rows.update({i: 0.02 for i in ids})
rows[last] = 0.87654
with gzip.open(out, "wt") as f:
    f.write("#model_version:v2026.06.15,score_date:2026-12-26T12:00:21Z\ncve,epss,percentile\n")
    for i, s in rows.items():
        f.write("%s,%.5f,%.5f\n" % (i, s, 0.99 if i == last else 0.5))
SCORES
kill "$PID"
wait "$PID" 2>/dev/null
EPSS="http://127.0.0.1:$((PORT + 1))/scores.csv.gz"
start "http://127.0.0.1:$((PORT + 1))/known.json"
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(get /vulnerabilities | count '>Likelihood<')" != 0 ] && [ "$(marks /vulnerabilities)" != 0 ] && break
	sleep 0.5
done
check "the page has the column, and the score of the likeliest" "$(get /vulnerabilities | count '>Likelihood<') $(get /vulnerabilities | count '>88%</span>')" "1 1"
check "the one attackers use is still first" "$(get /vulnerabilities | grep -o 'CVERecord?id=CVE-[0-9-]*' | head -1)" 'CVERecord?id=CVE-2024-9143'
check "asked for by likelihood, the likeliest is first" "$(get '/vulnerabilities?by=likelihood' | grep -o 'CVERecord?id=CVE-[0-9-]*' | head -1)" "CVERecord?id=$LAST"
check "an update that fixes it has the score on the Patches page" "$([ "$(get /patches | count 'EPSS 88%</span>')" -ge 1 ] && echo yes)" yes
check "the spreadsheet has it" "$(get /vulnerabilities.csv | grep "^$LAST," | grep -c ',0.87654.\{0,1\}$' | sed 's/^[1-9][0-9]*$/yes/')" yes
check "and the API, the likeliest first when asked" "$(api '/vulnerabilities?by=likelihood&limit=1' | count "\"id\":\"$LAST\"")$(api '/vulnerabilities?by=likelihood&limit=1' | count '"epss":0.87654,"epss_percentile":0.99')" 11
check "an order nobody knows is refused" "$(api '/vulnerabilities?by=luck' | count 'byislikelihood')" 1
check "the scores were asked for once, and nothing said of a device" "$(grep -c '"GET /scores.csv.gz HTTP' "$DIR/served.out") $(grep 'GET' "$DIR/served.out" | grep -vc 'known.json\|scores.csv.gz')" "1 0"
if [ "${2:-}" = real ]; then
	kill "$PID"
	wait "$PID" 2>/dev/null
	report_kernel='{"hostname":"edge-01","os":"linux","arch":"amd64","agent":"0.30.0","interval":3600,"providers":["apt"],"updates":[{"provider":"apt","name":"linux-image-generic","current":"6.8.0-31.31","target":"6.8.0-40.40","security":true,"cves":["CVE-2024-36971"]}]}'
	start ""
	check "a device reports a fix of one that CISA lists" "$(report "$C" "$report_kernel")" 200
	for _ in $(seq 1 180); do
		[ "$(marks '/vulnerabilities?q=cve-2024-36971')" != 0 ] && break
		sleep 0.5
	done
	check "with CISA's own list it is marked" "$(marks '/vulnerabilities?q=cve-2024-36971')" 1
	check "and the test's own is not" "$(marks '/vulnerabilities?q=cve-2024-9143')" 0
fi

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
