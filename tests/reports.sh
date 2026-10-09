#!/bin/sh
# End-to-end test of the Reports, End of support and Software rules pages.
#
#   sh tests/reports.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), gives it
# four made-up devices that report their system and their software, and
# checks, against the real database:
#
#   1. a report is set up, made, kept, listed and handed out again, and is
#      what the page's own spreadsheet is; only the newest few are kept; a
#      restart loses nothing; removing it removes what it made
#   2. who may: a viewer reads and downloads and sets nothing up, and the
#      administrator token, which is no account, has no reports
#   3. the End of support page places each device, in order, with its
#      spreadsheet and the Dashboard's count
#   4. rules about software are made, checked through the database, listed
#      with what breaks them, and deleted; a restart keeps them
#
# Installs nothing.
set -u
PB=${1:?usage: reports.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${REPORTS_TEST_PORT:-18530}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/admin
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
atleast() { # description, actual, least
	if [ "$2" -ge "$3" ] 2>/dev/null; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want at least $3"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
count() { grep -o "$1" | wc -l | tr -d ' '; }
start() {
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in $(seq 1 40); do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
csrf() { curl -s -b "$1" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1; }

start
trap finish EXIT
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(curl -s -b "$JAR" $URL/add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() { curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { # name, system id, version, system, packages
	D=$(join "$1")
	code -H "Authorization: Bearer $D" -H 'Content-Type: application/json' -d "{\"hostname\":\"$1\",\"os\":\"linux\",\"arch\":\"amd64\",\"agent\":\"0.41.0\",\"interval\":3600,\"providers\":[\"apt\"],\"updates\":[],\"asset\":{\"system_id\":\"$2\",\"version\":\"$3\",\"system\":\"$4\"},\"software\":[$5]}" $URL/api/v1/report
}
pkg() { printf '{"kind":"%s","name":"%s","version":"%s"}' "$1" "$2" "$3"; }
check "four devices report their system and their software" \
	"$(report old-a ubuntu 18.04 'Ubuntu 18.04.6 LTS' "$(pkg apt openssl 3.0.2-0ubuntu1),$(pkg apt telnet 0.17)")$(report old-b ubuntu 16.04 'Ubuntu 16.04.7 LTS' "$(pkg apt openssl 3.0.13-0ubuntu3),$(pkg apt Telnetd 0.17)")$(report roll-c arch '' 'Arch Linux' "$(pkg pacman openssl 3.3.2-1)")$(report odd-d plan9 4 'Plan 9' "$(pkg apt curl 8.5.0)")" 200200200200
for who in omar:operator vera:viewer; do
	name=${who%%:*}
	curl -s -b "$JAR" -d "csrf=$CSRF" -d "name=$name" -d "role=${who#*:}" -d "password=$name-password-12345" -o /dev/null $URL/accounts
	check "$name signs in" "$(code -c "$DIR/$name" -d "name=$name" -d "token=$name-password-12345" $URL/login)" 303
done
O=$DIR/omar
V=$DIR/vera
OC=$(csrf "$O")
VC=$(csrf "$V")

echo "1. a report, made and kept"
check "the Reports page opens for an operator, with nothing on it" "$(code -b "$O" $URL/reports)$(curl -s -b "$O" $URL/reports | count 'There is no report yet')" 2001
check "a report of the Devices page is set up" "$(code -b "$O" -d "csrf=$OC" -d 'name=Every device' -d 'of=/|' -d every=day -d hour=6 -d keep=2 $URL/reports)" 303
ID=$(curl -s -b "$O" $URL/reports | sed -n 's/.*action="\/reports\/\([0-9a-f]*\)\/now".*/\1/p' | head -1)
check "it is listed, with when it is made" "$([ -n "$ID" ] && echo yes)$(curl -s -b "$O" $URL/reports | count 'every day at 06:00')" yes1
check "it is made at once" "$(code -b "$O" -d "csrf=$OC" $URL/reports/$ID/now)" 303
MADE=$(curl -s -b "$O" $URL/reports | sed -n "s/.*href=\"\(\/reports\/$ID\/made\/[0-9]*\)\".*/\1/p" | head -1)
check "the page links to what it made, with its four lines" "$([ -n "$MADE" ] && echo yes)$(curl -s -b "$O" $URL/reports | count '4 lines')" yes1
curl -s -b "$O" "$URL$MADE" >"$DIR/made.csv"
curl -s -b "$O" $URL/devices.csv >"$DIR/devices.csv"
check "what it made is the Devices page's own spreadsheet" "$(cmp -s "$DIR/made.csv" "$DIR/devices.csv" && echo same)$(wc -l <"$DIR/made.csv" | tr -d ' ')" same5
check "it is a spreadsheet to download, named for the report" "$(curl -s -D - -o /dev/null -b "$O" "$URL$MADE" | tr -d '\r' | grep -c -i 'content-disposition: attachment; filename="patchbreech-report-Every-device-')" 1
for _ in 1 2 3; do
	sleep 1
	code -b "$O" -d "csrf=$OC" $URL/reports/$ID/now >/dev/null
done
check "made four times, it keeps the newest two" "$(curl -s -b "$O" $URL/reports | count "href=\"/reports/$ID/made/")" 2
check "the oldest is no longer handed out" "$(code -b "$O" "$URL$MADE")" 404
pb_stored "$DIR/stored"
check "a backup holds the report and both of what it made" "$(grep -c '"reports":\[{"id":"'"$ID"'"' "$DIR/stored")$(grep -c "^{\"report_result\":{\"report\":\"$ID\"" "$DIR/stored")" 12
kill "$PID"
wait "$PID" 2>/dev/null
start
check "after a restart the report and what it made are there" "$(curl -s -b "$O" $URL/reports | count 'Every device')$(curl -s -b "$O" $URL/reports | count "href=\"/reports/$ID/made/")" 12
NEWEST=$(curl -s -b "$O" $URL/reports | sed -n "s/.*href=\"\(\/reports\/$ID\/made\/[0-9]*\)\".*/\1/p" | head -1)
check "and is still handed out whole" "$(curl -s -b "$O" "$URL$NEWEST" | wc -l | tr -d ' ')" 5

echo "2. who may"
check "a viewer sees the report and may download what it made" "$(curl -s -b "$V" $URL/reports | count 'Every device')$(code -b "$V" "$URL$NEWEST")" 1200
check "but is offered no new report and no button" "$(curl -s -b "$V" $URL/reports | count 'action="/reports')" 0
check "and may set none up, make none and remove none" "$(code -b "$V" -d "csrf=$VC" -d name=x -d 'of=/|' -d every=day -d hour=6 $URL/reports)$(code -b "$V" -d "csrf=$VC" $URL/reports/$ID/now)$(code -b "$V" -d "csrf=$VC" $URL/reports/$ID/remove)" 403403403
check "the administrator token, which is no account, sets none up" "$(code -b "$JAR" -d "csrf=$CSRF" -d name=x -d 'of=/|' -d every=day -d hour=6 $URL/reports)" 400
check "a report of a page with no spreadsheet is refused" "$(code -b "$O" -d "csrf=$OC" -d name=x -d 'of=/tags|' -d every=day -d hour=6 $URL/reports)" 400
check "removed, it and what it made are gone" "$(code -b "$O" -d "csrf=$OC" $URL/reports/$ID/remove)$(curl -s -b "$O" $URL/reports | count 'Every device')$(code -b "$O" "$URL$NEWEST")" 3030404
pb_stored "$DIR/stored2"
check "from the database too" "$(grep -c '"report_result"' "$DIR/stored2")" 0

echo "3. the End of support page"
page=$(curl -s -b "$V" $URL/support)
check "it lists the four devices" "$(echo "$page" | count '<td class="name"><a href="/devices/')" 4
check "two on a system whose support has ended, one rolling, one not known" "$(echo "$page" | count '<span class="label danger">ended</span>')$(echo "$page" | count '<span class="label">rolling</span>')$(echo "$page" | count '<span class="label">not known</span>')" 211
check "the one that ended longest ago is first" "$(echo "$page" | grep -o '>old-[ab]</a>' | head -1)" ">old-b</a>"
check "narrowed to what ended" "$(curl -s -b "$V" "$URL/support?state=ended" | count '<td class="name"><a href="/devices/')" 2
check "its spreadsheet says when" "$(curl -s -b "$V" "$URL/support.csv?state=ended" | grep -c '^old-a,Ubuntu 18.04.6 LTS,Ubuntu 18.04 LTS,support has ended,2023-05-31,-')" 1
check "the Dashboard counts them and leads here" "$(curl -s -b "$V" $URL/dashboard | count '<a class="tile danger" href="/support?state=ended"><strong>2</strong>')" 1

echo "4. rules about software"
rule() { code -b "$JAR" -d "csrf=$CSRF" "$@" $URL/settings/rules; }
check "an administrator makes three rules" "$(rule -d 'name=No telnet' -d 'pattern=telnet*' -d must=absent)$(rule -d kind=apt -d pattern=openssl -d must=atleast -d version=3.0.13-0ubuntu3)$(rule -d 'name=curl everywhere' -d pattern=curl -d must=present)" 303303303
check "an operator may read them and make none" "$(code -b "$O" $URL/rules)$(code -b "$O" -d "csrf=$OC" -d pattern=nmap -d must=absent $URL/settings/rules)" 200403
check "a rule about a version without a kind is refused, with why" "$(curl -s -b "$JAR" -d "csrf=$CSRF" -d pattern=openssl -d must=atleast $URL/settings/rules | count 'A rule that asks for at least a version needs a kind of package')" 1
page=$(curl -s -b "$V" $URL/rules)
check "the page lists the three" "$(echo "$page" | count '<a href="/rules?rule=')" 3
row() { echo "$page" | tr '\n' ' ' | sed 's/<tr>/\n<tr>/g' | grep "$1"; }
check "telnet breaks its rule on one device: a package's name is matched as it is written" "$(row 'No telnet' | count '<span class="label danger">1</span>')" 1
check "an older openssl breaks its rule on one device, and pacman's is not judged by apt's order" "$(row 'apt packages named openssl' | count '<span class="label danger">1</span>')" 1
check "three devices have no curl" "$(row 'curl everywhere' | count '<span class="label danger">3</span>')" 1
TEL=$(echo "$page" | sed -n 's/.*<a href="\/rules?rule=\([0-9a-f]*\)">No telnet<.*/\1/p' | head -1)
open=$(curl -s -b "$V" "$URL/rules?rule=$TEL")
check "opened, the rule names the device and the package" "$(echo "$open" | count '>old-a</a>')$(echo "$open" | count 'says it must not be. Remove it.')" 11
check "its spreadsheet has that line" "$(curl -s -b "$V" "$URL/rules.csv?rule=$TEL" | grep -c '^No telnet,packages named telnet\* must not be installed,old-a,breaks the rule,apt,telnet,0.17,')" 1
kill "$PID"
wait "$PID" 2>/dev/null
start
check "after a restart the rules are there, and still checked" "$(curl -s -b "$V" $URL/rules | count '<a href="/rules?rule=')$(curl -s -b "$V" $URL/rules | tr '\n' ' ' | sed 's/<tr>/\n<tr>/g' | grep 'curl everywhere' | count '<span class="label danger">3</span>')" 31
check "an administrator deletes one" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/settings/rules/$TEL/delete)$(curl -s -b "$V" $URL/rules | count '<a href="/rules?rule=')" 3032
check "the portal's log has no error" "$(grep -c 'level=error' "$DIR/portal.out")" 0

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
