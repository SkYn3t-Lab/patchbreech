#!/bin/sh
# End-to-end test that the portal's pages stay fast with a fleet behind them.
#
#   sh tests/speed.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), fills it
# with 200 made-up devices that each report 300 pending updates and 1500
# installed packages (tests/fleet.py), and then
#
#   1. asks for every page, filter, spreadsheet and API answer five times
#      and fails for each whose middle time is above the limit, naming it
#      and its time
#   2. times a device's report, its asking for work and its result while two
#      readers ask for the Devices and Patches pages without a pause
#   3. changes what a device reports and checks that the pages which are
#      kept between requests show the change at once, and its end
#   4. checks that a page with more lines than it shows says so, and that
#      its search reaches the lines it does not show
#
# The limits. What is aimed at is 300 ms for a page and 50 ms for a device's
# report, on a small machine with two processors. The test allows three
# times that for a page (900 ms) and four times that for a report (200 ms),
# so that it does not fail because something else was running beside it,
# and still fails when a page goes back to taking seconds, which is what
# each of them took before: 2 to 8 seconds.
#
# The Software pages and their spreadsheet and API answer are held to 6
# seconds instead. They read every device's whole list for every request
# and take about a second at this size; making them fast needs the
# database to keep a summary as reports arrive, which is not built.
#
# Needs python3. It takes about two minutes. Installs nothing.
set -u
PB=${1:?usage: speed.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
command -v python3 >/dev/null 2>&1 || { echo "CANNOT RUN: python3 is needed to load the portal and time its pages"; exit 3; }
HERE=$(cd "$(dirname "$0")" && pwd)
PORT=${SPEED_TEST_PORT:-18512}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
DEVICES=${SPEED_TEST_DEVICES:-200}
PAGE_LIMIT=${SPEED_TEST_PAGE_MS:-900}
SOFTWARE_LIMIT=${SPEED_TEST_SOFTWARE_MS:-6000}
AGENT_LIMIT=${SPEED_TEST_AGENT_MS:-200}
SOFTWARE="software,software search,software kind,software device,software.csv,api software"
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
fleet() { python3 -I "$HERE/fleet.py" "$@"; }
finish() {
	kill "$PID" 2>/dev/null
	wait "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
PID=$!
trap finish EXIT
for _ in $(seq 1 100); do
	[ "$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 $URL/login)" = 200 ] && break
	kill -0 "$PID" 2>/dev/null || { echo "CANNOT RUN: the portal did not start: $(tail -1 "$DIR/portal.out")"; exit 3; }
	sleep 0.2
done
fleet load $URL "$DIR/data" "$DEVICES" "$DIR/state" || { echo "  FAIL  the portal could not be filled with $DEVICES devices"; exit 1; }
COOKIE=$(cat "$DIR/state/session")
KEY=$(cat "$DIR/state/key")
WHO=$(head -1 "$DIR/state/devices" | cut -d' ' -f1)
get() { curl -s --max-time 60 -H "Cookie: $COOKIE" "$URL$1"; }
api() { curl -s --max-time 60 -H "Authorization: Bearer $KEY" "$URL/api/v2$1"; }
report() { curl -s -o /dev/null -w '%{http_code}' --max-time 60 -H "Authorization: Bearer $WHO" -H 'Content-Type: application/json' -d "$1" $URL/api/v1/report; }

echo "1. every page and API answer, with $DEVICES devices behind it"
fleet pages $URL "$DIR/state" --limit "$PAGE_LIMIT" --except "$SOFTWARE" >"$DIR/pages" 2>&1
check "every page is answered within $PAGE_LIMIT ms" "$?" 0
grep -E '^(SLOW|fleet:)' "$DIR/pages" | sed 's/^/        /'
fleet pages $URL "$DIR/state" --times 3 --limit "$SOFTWARE_LIMIT" --only "$SOFTWARE" >"$DIR/software" 2>&1
check "the Software pages, which read every device's list, within $SOFTWARE_LIMIT ms" "$?" 0
grep -E '^(SLOW|fleet:)' "$DIR/software" | sed 's/^/        /'
echo "        the slowest five:"
cat "$DIR/pages" "$DIR/software" | grep -v -E '^(page|SLOW|fleet:)' | awk '{ print $(NF-3), $0 }' | sort -n -r | head -5 | cut -d' ' -f2- | sed 's/^/        /'

echo "2. a device's calls while pages are being read"
fleet agent $URL "$DIR/state" --times 20 --limit "$AGENT_LIMIT" >"$DIR/agent" 2>&1
check "a report, a poll and a result are each answered within $AGENT_LIMIT ms" "$?" 0
sed 's/^/        /' "$DIR/agent"

echo "3. what is kept between requests follows a change at once"
before=$(get '/patches?q=zz-speed-marker' | grep -c 'aria-label="Choose zz-speed-marker"')
check "a made-up update is on no page yet" "$before$(get '/vulnerabilities?q=cve-2026-99999' | grep -c 'CVE-2026-99999')" 00
check "a device reports it" "$(report '{"hostname":"fleet-0001","os":"linux","arch":"amd64","agent":"0.34.0","interval":3600,"providers":["apt"],"updates":[{"provider":"apt","name":"zz-speed-marker","current":"1.0","target":"1.1","security":true,"cves":["CVE-2026-99999"]},{"provider":"apt","name":"linux-image-generic","current":"6.8.0-1","target":"6.8.0-2"}]}')" 200
check "the Patches page shows it" "$(get '/patches?q=zz-speed-marker' | grep -c 'aria-label="Choose zz-speed-marker"')" 1
check "and counts it under what installing takes" "$(get '/patches?q=zz-speed-marker' | grep -o 'routine <span class="count">1</span>' | wc -l | tr -d ' ')" 1
check "the Vulnerabilities page shows what it fixes" "$(get '/vulnerabilities?q=cve-2026-99999' | grep -c 'CVERecord?id=CVE-2026-99999')" 1
# By name: the list has a line for every update of every device and comes a
# page at a time, so one update is asked for and not looked for on a page.
check "the API's patches have it" "$(api '/patches?name=zz-speed-marker' | grep -c '"name": "zz-speed-marker"')" 1
check "the API's vulnerabilities have it" "$(api /vulnerabilities | grep -c '"id": "CVE-2026-99999"')" 1
check "the spreadsheet of vulnerabilities has it" "$(get /vulnerabilities.csv | grep -c '^CVE-2026-99999,')" 1
check "the device carries the tag for an update that needs a restart" "$(get '/?q=fleet-0001' | grep -c '<span class="label">updates-need-restart</span>')" 1
check "the device reports that nothing is pending" "$(report '{"hostname":"fleet-0001","os":"linux","arch":"amd64","agent":"0.34.0","interval":3600,"providers":["apt"]}')" 200
check "the Patches page no longer shows it" "$(get '/patches?q=zz-speed-marker' | grep -c 'aria-label="Choose zz-speed-marker"')" 0
check "nor the Vulnerabilities page" "$(get '/vulnerabilities?q=cve-2026-99999' | grep -c 'CVERecord?id=CVE-2026-99999')" 0
check "nor the API" "$(api /patches | grep -c '"name": "zz-speed-marker"')$(api /vulnerabilities | grep -c '"id": "CVE-2026-99999"')" 00
check "and the device is tagged as up to date" "$(get '/?q=fleet-0001' | grep -c '<span class="label">up-to-date</span>')$(get '/?q=fleet-0001' | grep -c '<span class="label">updates-need-restart</span>')" 10

echo "4. a list that is cut says so, and its search reaches the rest"
lines=$(( (DEVICES - 1) * 300 ))
check "the Patches page shows the first 500 lines" "$(get /patches | grep -c 'aria-label="Choose ')" 500
check "and says how many there are" "$(get /patches | grep -c "The first 500 of $lines are shown, and ticking reaches only those. Search for a name, choose what installing takes, or download the spreadsheet for all of them.")" 1
check "its search finds a line that is not among them" "$(get '/patches?q=package-299' | grep -c 'aria-label="Choose package-299"')" "$((DEVICES - 1))"
check "its second page shows the next 500, and says which" "$(get '/patches?from=500' | grep -c 'aria-label="Choose ')$(get '/patches?from=500' | grep -c "501 to 1000 of $lines are shown")" 5001
check "the first page leads to the second and the second back" "$(get /patches | grep -c '<a class="chip" href="/patches?from=500">Next 500</a>')$(get '/patches?from=500' | grep -c '<a class="chip" href="/patches">Previous 500</a>')" 11
check "ticking on the second page stays on it" "$(get '/patches?from=500' | grep -c 'href="/patches?tick=all&amp;from=500">Tick all</a>')$(get '/patches?tick=all&from=500' | grep -c 'aria-label="Choose [^"]*" checked')" 1500
check "the spreadsheet has every line" "$(get /patches.csv | grep -c ',apt,package-')" "$lines"
check "the Devices page shows every device while there are no more than 500" "$(get / | grep -c '<td class="name"><a href="/devices/')" "$DEVICES"
check "its search finds one by name" "$(get '/?q=fleet-0100' | grep -c '<td class="name"><a href="/devices/')" 1
check "and by tag" "$(get '/?tag=ring-a' | grep -c '<td class="name"><a href="/devices/')" "$((DEVICES / 10))"
check "the Tags page names six devices of a tag and links to the rest" "$(get /tags | grep -c "<a href=\"/?tag=ring-a\">and $((DEVICES / 10 - 6)) more</a>")" 1

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
