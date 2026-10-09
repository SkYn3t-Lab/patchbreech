#!/bin/sh
# End-to-end test of the Security settings page: what each device's scan
# found when it checked the machine's security settings.
#
#   sh tests/security-settings.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, joins
# four made-up devices, three of which report how their security settings
# were found, and checks the page across devices, the page for one device,
# the filters, the spreadsheet, the device's own page, who may look, and
# that a later report and an ended device change the page. Checks nothing
# on the machine it runs on and changes nothing there.
set -u
PB=${1:?usage: security-settings.sh /path/to/patchbreech}
PORT=${SECSETTINGS_TEST_PORT:-18513}
URL=http://127.0.0.1:$PORT
command -v curl >/dev/null || { echo "CANNOT RUN: curl is not installed"; exit 3; }
[ -x "$PB" ] || { echo "CANNOT RUN: $PB is not a program that can be run"; exit 3; }
. "$(dirname "$0")/database.sh"
pb_database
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
up=no
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code $URL/login)" = 200 ] && up=yes && break
	sleep 0.3
done
if [ "$up" = no ]; then
	echo "CANNOT RUN: the portal did not start on $URL:"
	cat "$DIR/portal.out"
	exit 3
fi
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(get /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() { curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enrol | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }
# The lines of a page that are a check, across devices or on one device.
rows() { count '<tr data-check="'; }
# The first check a page lists.
first() { grep -o '<tr data-check="[a-z0-9-]*"' | head -1 | sed 's/.*="//; s/"//'; }

ROOT_OK='{"id":"ssh-root-login","group":"ssh","title":"Root cannot sign in over SSH with a password","why":"The root account exists on every machine.","status":"passed","found":"PermitRootLogin is prohibit-password.","refs":["NIST SP 800-53 Rev. 5 AC-17"]}'
ROOT_BAD='{"id":"ssh-root-login","group":"ssh","title":"Root cannot sign in over SSH with a password","why":"The root account exists on every machine.","status":"failed","found":"PermitRootLogin is yes.","fix":"Set PermitRootLogin prohibit-password, then reload the SSH server.","refs":["NIST SP 800-53 Rev. 5 AC-17"]}'
PASS_OK='{"id":"ssh-password-auth","group":"ssh","title":"SSH does not accept passwords","why":"A key cannot be guessed the way a password can.","status":"passed","found":"PasswordAuthentication is no."}'
PASS_BAD='{"id":"ssh-password-auth","group":"ssh","title":"SSH does not accept passwords","why":"A key cannot be guessed the way a password can.","status":"failed","found":"PasswordAuthentication is yes.","fix":"Set PasswordAuthentication no, then reload the SSH server."}'
FW_BAD='{"id":"fw-incoming","group":"system","title":"A firewall filters incoming traffic","why":"Without one, every service that listens is reachable.","status":"failed","found":"No rule filters incoming traffic.","fix":"Turn the firewall on."}'
FW_UNKNOWN='{"id":"fw-incoming","group":"system","title":"A firewall filters incoming traffic","why":"Without one, every service that listens is reachable.","status":"not_checked","reason":"Reading the firewall rules failed: Operation not permitted. patchbreech was not running as root here, which this needs."}'
TMP_NONE='{"id":"mnt-tmp","group":"system","title":"/tmp cannot hold anything that runs","why":"Everyone can write there.","status":"not_applicable","reason":"/tmp is not a file system of its own on this machine."}'
BITLOCKER='{"id":"win-bitlocker-system","group":"protection","title":"BitLocker protects the system drive","why":"Without it, whoever takes the disk reads everything on it.","status":"failed","found":"=C: is not encrypted.","fix":"Turn BitLocker on for the system drive."}'
linux() { echo "{\"hostname\":\"$1\",\"os\":\"linux\",\"arch\":\"amd64\",\"agent\":\"0.37.0\",\"interval\":3600,\"providers\":[\"apt\"],\"updates\":[],\"compliance\":{\"catalogue\":\"linux-1\",\"results\":[$2]}}"; }

echo "1. nothing known yet"
check "the page opens" "$(code -b "$JAR" $URL/security-settings)" 200
check "and says no device has reported" "$(get /security-settings | count 'No device has reported its security settings yet')" 1
check "the navigation has it" "$(get / | count '<a href="/security-settings"')" 1
check "the spreadsheet is a heading alone" "$(get /security-settings.csv | grep -c .)" 1

echo "2. three devices report their security settings, a fourth reports none"
A=$(join web-01)
B=$(join db-01)
C=$(join build-win)
D=$(join edge-01)
check "one that fails two checks" "$(report "$A" "$(linux web-01 "$ROOT_OK,$PASS_BAD,$FW_BAD,$TMP_NONE")")" 200
check "one that fails two and could not read a third" "$(report "$B" "$(linux db-01 "$ROOT_BAD,$PASS_BAD,$FW_UNKNOWN")")" 200
check "one with another system's checks" "$(report "$C" "{\"hostname\":\"build-win\",\"os\":\"windows\",\"arch\":\"amd64\",\"agent\":\"0.37.0\",\"interval\":3600,\"providers\":[\"winget\"],\"updates\":[],\"compliance\":{\"catalogue\":\"windows-1\",\"results\":[$BITLOCKER]}}")" 200
check "one whose report holds none" "$(report "$D" '{"hostname":"edge-01","os":"linux","arch":"amd64","agent":"0.30.0","interval":3600,"providers":["apk"],"updates":[]}')" 200
AID=${A%.*}
BID=${B%.*}
CID=${C%.*}
DID=${D%.*}
page=$(get /security-settings)
check "five different checks are listed" "$(echo "$page" | rows)" 5
check "the totals say so, result by result" "$(echo "$page" | count '5 different checks on 3 devices, 8 results in all. 5 failed, 1 could not be checked, 1 passed and 1 does not apply\.')" 1
check "the check failed on the most devices comes first" "$(echo "$page" | first)" ssh-password-auth
check "and counts both devices, naming neither" "$(echo "$page" | grep -A3 '<tr data-check="ssh-password-auth"' | count '<a href="/?of=setting:failed|ssh-password-auth">2 devices</a>\|>web-01</a>\|>db-01</a>')" 1
of=$(get '/?of=setting:failed%7Cssh-password-auth')
check "the count leads to those two devices on the Devices page" "$(echo "$of" | grep -c '<td class="name"><a href="/devices/') $(echo "$of" | count '>web-01</a></td>\|>db-01</a></td>')" "2 2"
check "which says which devices they are" "$(echo "$of" | count '<span class="chip on">failing ssh-password-auth</span>')" 1
check "a check one device failed and another could not read says both" "$(echo "$page" | grep -A4 '<tr data-check="fw-incoming"' | count 'of=setting:failed|fw-incoming">1 device</a>\|of=setting:not_checked|fw-incoming">1 device</a>')" 2
check "and each count leads to its one device" "$(get '/?of=setting:failed%7Cfw-incoming' | grep -c '<td class="name"><a href="/devices/') $(get '/?of=setting:not_checked%7Cfw-incoming' | grep -c '<td class="name"><a href="/devices/')" "1 1"
check "every device is listed with its counts, the most failures first" "$(echo "$page" | grep -o '<tr data-device="[a-z0-9-]*"' | sed 's/.*="//; s/"//' | tr '\n' ' ')" 'db-01 web-01 build-win '
check "the device that reports none is counted" "$(echo "$page" | grep 'id="silent"' | count '<a href="/?of=no-settings">1 device reports no security settings</a>')" 1
check "and the count leads to it" "$(get '/?of=no-settings' | count '<td class="name"><a href="/devices/'"$DID"'">edge-01</a></td>')" 1
check "nothing calls the checks by a benchmark's name" "$(echo "$page" | grep -c 'ompliant\|CIS \|STIG')" 0

echo "3. one device"
one=$(get "/security-settings?device=$BID")
check "every check it reported is listed" "$(echo "$one" | rows)" 3
check "with its own totals" "$(echo "$one" | count 'of 3 checks, 2 failed, 1 could not be checked, 0 passed and 0 do not apply\.')" 1
check "what failed comes first, what could not be checked last" "$(echo "$one" | grep -o 'data-result="[a-z_]*"' | sed 's/.*="//; s/"//' | tr '\n' ' ')" 'failed failed not_checked '
check "a failure says what was found" "$(echo "$one" | count 'PermitRootLogin is yes\.')" 1
check "and how to put it right" "$(echo "$one" | count 'Set PermitRootLogin prohibit-password, then reload the SSH server\.')" 1
check "and what the check expects, and why" "$(echo "$one" | count '<strong>Root cannot sign in over SSH with a password</strong><div class="meta">The root account exists on every machine\.')" 1
check "and the control it relates to" "$(echo "$one" | count 'NIST SP 800-53 Rev. 5 AC-17')" 1
check "a check that could not be made says why" "$(echo "$one" | count 'Reading the firewall rules failed: Operation not permitted\.')" 1
check "a check that does not apply says why" "$(get "/security-settings?device=$AID&result=not_applicable" | count '/tmp is not a file system of its own on this machine\.')" 1
check "a device that reports none says so" "$(get "/security-settings?device=$DID" | count '>edge-01</a> reports no security settings\.')" 1

echo "4. filters"
check "by result" "$(get '/security-settings?result=failed' | rows)" 4
check "what could not be checked" "$(get '/security-settings?result=not_checked' | first)" fw-incoming
check "what passed" "$(get '/security-settings?result=passed' | rows)" 1
check "what does not apply" "$(get '/security-settings?result=not_applicable' | first)" mnt-tmp
check "by the name of a check" "$(get '/security-settings?q=ssh-root' | rows)" 1
check "by words in its title, whatever their case" "$(get '/security-settings?q=FIREWALL' | first)" fw-incoming
check "by group" "$(get '/security-settings?q=protection' | first)" win-bitlocker-system
check "by result and words together" "$(get '/security-settings?result=passed&q=ssh' | first)" ssh-root-login
check "a search that finds nothing says so" "$(get '/security-settings?q=zzzz' | count 'Nothing matches')" 1
check "a result that is none is no filter" "$(get '/security-settings?result=bogus' | rows)" 5
check "one device, by result" "$(get "/security-settings?device=$BID&result=not_checked" | rows)" 1
check "one device, by what was found" "$(get "/security-settings?device=$BID&q=permitrootlogin" | first)" ssh-root-login
check "the chosen device stays chosen in the form" "$(get "/security-settings?device=$BID&result=failed" | count "<option value=\"$BID\" selected>db-01</option>")" 1
check "a device that is not one shows nothing" "$(get '/security-settings?device=../../portal' | rows)" 0
check "and says so" "$(get '/security-settings?device=../../portal' | count 'No such device reports security settings')" 1
check "what is searched for is not markup on the page" "$(get '/security-settings?q=%3Cscript%3Ealert(1)%3C/script%3E' | count '<script>alert')" 0

echo "5. the device's own page"
dev=$(get /devices/$BID)
check "it counts what failed, linked to those checks" "$(echo "$dev" | count "href=\"/security-settings?device=$BID&amp;result=failed\">2 failed</a>")" 1
check "and what could not be checked" "$(echo "$dev" | count "href=\"/security-settings?device=$BID&amp;result=not_checked\">1 could not be checked</a>")" 1
check "and links to every check" "$(echo "$dev" | count "href=\"/security-settings?device=$BID\">All 3 checks, with what each found</a>")" 1
check "a device that reports none has no such part" "$(get /devices/$DID | count 'id="security-settings"')" 0

echo "6. the spreadsheet"
sheet=$(get /security-settings.csv)
check "a heading and a line for each result on each device" "$(echo "$sheet" | grep -c .)" 9
check "the heading names every column" "$(echo "$sheet" | head -1 | tr -d '\r')" 'device,set of checks,check,group,what it checks,result,found,why it could not be checked or does not apply,how to put it right,why it matters,related controls'
check "a failure has what was found and how to put it right" "$(echo "$sheet" | grep -c '^db-01,linux-1,ssh-root-login,ssh,Root cannot sign in over SSH with a password,failed,PermitRootLogin is yes.,,"Set PermitRootLogin prohibit-password, then reload the SSH server.",The root account exists on every machine.,NIST SP 800-53 Rev. 5 AC-17')" 1
check "a check that could not be made has its reason" "$(echo "$sheet" | grep -c '^db-01,linux-1,fw-incoming,system,A firewall filters incoming traffic,could not be checked,,"Reading the firewall rules failed')" 1
check "one that does not apply says so in words" "$(echo "$sheet" | grep -c '^web-01,linux-1,mnt-tmp,system,/tmp cannot hold anything that runs,does not apply,,/tmp is not a file system')" 1
check "a cell a spreadsheet would read as a formula is made plain" "$(echo "$sheet" | grep -c "^build-win,windows-1,win-bitlocker-system,protection,BitLocker protects the system drive,failed,'=C: is not encrypted.,")" 1
check "it is offered as a file to keep" "$(curl -s -D - -o /dev/null --max-time 10 -b "$JAR" $URL/security-settings.csv | grep -ic '^content-disposition: attachment; filename="patchbreech-security-settings-')" 1

echo "7. who may look"
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=vera -d role=viewer -d password=viewer-password-123 -o /dev/null $URL/accounts
code -c "$DIR/vera" -d name=vera -d token=viewer-password-123 $URL/login >/dev/null
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=patcher -d p_devices=read -d p_vulnerabilities=read -d p_keys=write -o /dev/null $URL/roles
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=pat -d role=patcher -d password=patcher-password-123 -o /dev/null $URL/accounts
code -c "$DIR/pat" -d name=pat -d token=patcher-password-123 $URL/login >/dev/null
check "the pages need a session" "$(code $URL/security-settings)$(code $URL/security-settings.csv)" 303303
check "a viewer, who reads the inventory, may read both" "$(code -b "$DIR/vera" $URL/security-settings)$(code -b "$DIR/vera" $URL/security-settings.csv)" 200200
check "a role without the inventory was made and signed in" "$(code -b "$DIR/pat" $URL/devices/$BID)" 200
check "it is refused both" "$(code -b "$DIR/pat" $URL/security-settings)$(code -b "$DIR/pat" "$URL/security-settings.csv")" 403403
check "and one device's checks" "$(code -b "$DIR/pat" "$URL/security-settings?device=$BID")" 403
check "the refusal holds none of the results" "$(curl -s --max-time 10 -b "$DIR/pat" $URL/security-settings | count 'ssh-root-login')" 0
check "its menu does not have the page" "$(curl -s --max-time 10 -b "$DIR/pat" $URL/ | count 'href="/security-settings"')" 0
check "and a device's page does not show its results to it" "$(curl -s --max-time 10 -b "$DIR/pat" $URL/devices/$BID | count 'security-settings')" 0
VCSRF=$(curl -s -b "$DIR/vera" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
KEY=$(curl -s -b "$DIR/vera" -d "csrf=$VCSRF" -d label=report -d ends=never -d where=all -d p_inventory=read -d p_devices=read $URL/account/keys | grep -o 'pb_[0-9a-f]*_[0-9a-f]*' | head -1)
check "an API key was made" "$([ -n "$KEY" ] && echo yes)" yes
check "an API key is not a session: the page does not open for one" "$(code -H "Authorization: Bearer $KEY" $URL/security-settings)$(code -H "Authorization: Bearer $KEY" $URL/security-settings.csv)" 303303
# js expression -> the expression applied to the JSON on standard input, as text
js() { python3 -I -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
ans=$(curl -s --max-time 10 -H "Authorization: Bearer $KEY" $URL/api/v2/security-settings)
check "the API gives that key every device's counts, the most failures first" "$(echo "$ans" | js '" ".join("%s:%d/%d/%d/%d" % (x["device"], x["failed"], x["not_checked"], x["passed"], x["not_applicable"]) for x in d["devices"])')" "db-01:2/1/0/0 web-01:2/0/1/1 build-win:1/0/0/0"
check "each device's set of checks" "$(echo "$ans" | js '" ".join(x["catalogue"] for x in d["devices"])')" "linux-1 linux-1 windows-1"
check "each result as the device reported it" "$(echo "$ans" | js '[r for x in d["devices"] if x["device"] == "db-01" for r in x["results"] if r["id"] == "ssh-root-login"][0]["fix"]')" "Set PermitRootLogin prohibit-password, then reload the SSH server."
check "why a check could not be made" "$(echo "$ans" | js '[r for x in d["devices"] if x["device"] == "db-01" for r in x["results"] if r["id"] == "fw-incoming"][0]["status"]')" not_checked
check "and the device that reports none" "$(echo "$ans" | js '" ".join(x["device"] + ":" + x["device_id"] for x in d["not_reporting"])')" "edge-01:$DID"
PCSRF=$(curl -s -b "$DIR/pat" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
PKEY=$(curl -s -b "$DIR/pat" -d "csrf=$PCSRF" -d label=patches -d ends=never -d where=all -d p_devices=read $URL/account/keys | grep -o 'pb_[0-9a-f]*_[0-9a-f]*' | head -1)
check "a key without the inventory was made" "$([ -n "$PKEY" ] && echo yes)" yes
check "a key whose owner's role is without the inventory is refused them, and told why" "$(curl -s --max-time 10 -H "Authorization: Bearer $PKEY" $URL/api/v2/security-settings | js 'd["error"]')" "this key's account has the role patcher, which does not have the permission inventory at the level read"
LKEY=$(curl -s -b "$DIR/vera" -d "csrf=$VCSRF" -d label=less -d ends=never -d where=all -d p_devices=read $URL/account/keys | grep -o 'pb_[0-9a-f]*_[0-9a-f]*' | head -1)
check "so is a key made without it by somebody who has it" "$(curl -s --max-time 10 -H "Authorization: Bearer $LKEY" $URL/api/v2/security-settings | js 'd["error"]')" "this key needs the permission inventory at the level read, and has no access to it"

echo "8. the page follows the devices"
check "a later report with the setting put right" "$(report "$B" "$(linux db-01 "$ROOT_OK,$PASS_OK,$FW_UNKNOWN")")" 200
page=$(get /security-settings)
check "changes the totals" "$(echo "$page" | count '5 different checks on 3 devices, 8 results in all. 3 failed, 1 could not be checked, 3 passed and 1 does not apply\.')" 1
check "and the device's own count" "$(get /devices/$BID | count 'none failed')" 1
curl -s -b "$JAR" -d "csrf=$CSRF" -o /dev/null $URL/devices/$AID/revoke
page=$(get /security-settings)
check "a device whose access is ended leaves the page" "$(echo "$page" | count '>web-01</a>')" 0
check "with its results" "$(echo "$page" | count '4 different checks on 2 devices, 4 results in all. 1 failed, 1 could not be checked, 2 passed and 0 do not apply\.')" 1
check "and leaves the spreadsheet" "$(get /security-settings.csv | grep -c '^web-01,')" 0

echo "9. this machine, from a real scan"
case $(uname -s) in
Linux) SET=linux-1 CHECKS=56 ;;
FreeBSD) SET=freebsd-1 CHECKS=50 ;;
*) SET= ;;
esac
if [ -z "$SET" ]; then
	echo "  not run: there are no checks for $(uname -s) to scan this machine with"
else
	out=$(mint | "$PB" agent --portal $URL --enrol-file - --state "$DIR/agent.json" --once 2>&1)
	check "the agent enrolled and reported" "$(echo "$out" | grep -c 'Reported')" 1
	ME=$(get / | sed -n "s/.*href=\"\/devices\/\([0-9a-f]*\)\">$(hostname)<.*/\1/p" | head -1)
	check "it is listed" "$([ -n "$ME" ] && echo yes)" yes
	mine=$(get "/security-settings?device=$ME")
	check "the page lists every check of its system's set" "$(echo "$mine" | rows)" $CHECKS
	check "each with one of the four results" "$(echo "$mine" | count 'data-result="\(failed\|not_checked\|passed\|not_applicable\)"')" $CHECKS
	said=$(echo "$mine" | sed -n "s/.*of $CHECKS checks, \([0-9]*\) failed, \([0-9]*\) could not be checked, \([0-9]*\) passed and \([0-9]*\) do[es]* not apply\..*/\1 \2 \3 \4/p" | head -1)
	check "its totals are stated" "$([ -n "$said" ] && echo yes)" yes
	# shellcheck disable=SC2086
	set -- $said
	check "and add up to the checks listed" "$((${1:-0} + ${2:-0} + ${3:-0} + ${4:-0}))" $CHECKS
	check "what failed is as many lines as the totals say" "$(echo "$mine" | count 'data-result="failed"')" "${1:-none}"
	check "and so is what could not be checked" "$(echo "$mine" | count 'data-result="not_checked"')" "${2:-none}"
	check "the set of checks is named" "$(echo "$mine" | count "<span class=\"mono\">$SET</span>")" 1
	check "the spreadsheet has a line for each" "$(get /security-settings.csv | grep -c "^$(hostname),$SET,")" $CHECKS
	check "and its own page has the part that leads here" "$(get /devices/$ME | count 'id="security-settings"')" 1
	echo "  this machine: $1 failed, $2 could not be checked, $3 passed, $4 do not apply"
fi
check "the portal logged no fault of its own" "$(grep -ci 'level=error\|panic' "$DIR/portal.out")" 0

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
