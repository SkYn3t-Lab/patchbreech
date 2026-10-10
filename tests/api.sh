#!/bin/sh
# End-to-end test of the API for other programs.
#
#   sh tests/api.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, makes
# accounts and keys, and checks what a key may read and do, what it may not,
# what each permission at each level lets it do, the three ways of choosing
# its devices, each way of ending it, keys kept as earlier versions kept
# them, and that nothing private comes back. Needs python3 to read the
# answers. Installs nothing.
set -u
PB=${1:?usage: api.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
command -v python3 >/dev/null 2>&1 || { echo "CANNOT RUN: python3 is needed to read the API's answers"; exit 3; }
PORT=${API_TEST_PORT:-18508}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
get() { curl -s --max-time 10 -b "$JAR" "$URL$1"; }
# api key path [curl arguments] -> the answer; apic -> its status
api() { k=$1; path=$2; shift 2; curl -s --max-time 10 -H "Authorization: Bearer $k" "$@" "$URL/api/v2$path"; }
apic() { k=$1; path=$2; shift 2; code -H "Authorization: Bearer $k" "$@" "$URL/api/v2$path"; }
# js expression -> the expression applied to the JSON on standard input, as text
js() { python3 -I -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
# day n -> the date n days from today
day() { python3 -I -c 'import datetime,sys; print(datetime.date.today() + datetime.timedelta(days=int(sys.argv[1])))' "$1"; }
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}

boot() {
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
boot
trap finish EXIT
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(get /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
# The test provokes more refusals in a minute than the portal allows by default.
code -b "$JAR" -d "csrf=$CSRF" -d sign_in_failures=100 $URL/settings >/dev/null
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
A=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"web-01\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
AID=${A%.*}
ASECRET=${A#*.}
code -H "Authorization: Bearer $A" -H 'Content-Type: application/json' -d '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.29.0","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true},
 {"provider":"apt","name":"linux-image-generic","current":"6.8.0-60","target":"6.8.0-61","security":true},
 {"provider":"apt","name":"held-back","current":"1.0","blocked":"kept back"}],
 "asset":{"maker":"Dell Inc.","model":"Example Desktop","serial":"ABC1234","system":"Ubuntu 24.04.5 LTS"},
 "software":[{"kind":"apt","name":"openssl","version":"3.0.13"},{"kind":"apt","name":"curl","version":"8.5.0-1"}]}' $URL/api/v1/report >/dev/null
# An account of each role, and a key for each.
account() { # name role: makes the account and signs it in, with its cookies in $DIR/name
	curl -s -b "$JAR" -d "csrf=$CSRF" -d "name=$1" -d "role=$2" -d "password=$1-password-12345" -o /dev/null $URL/accounts
	code -c "$DIR/$1" -d "name=$1" -d "token=$1-password-12345" $URL/login >/dev/null
}
csrf() { curl -s -b "$DIR/$1" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1; }
mk() { # name [what the form sends] -> a key of that account
	n=$1; shift
	curl -s -b "$DIR/$n" -d "csrf=$(csrf "$n")" "$@" $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1
}
mkc() { n=$1; shift; code -b "$DIR/$n" -d "csrf=$(csrf "$n")" "$@" $URL/account/keys; } # the same -> its status
revoke() { code -b "$DIR/$1" -d "csrf=$(csrf "$1")" "$URL/account/keys/$(echo "$2" | cut -d_ -f2)/revoke"; } # name key
# What the form sends, in pieces. EVER: no end, every device. SEES: read in
# every area that can only be read. READS: read in every area that can be.
EVER="-d ends=never -d where=all"
SEES="-d p_inventory=read -d p_vulnerabilities=read -d p_tags=read -d p_activity=read -d p_overview=read"
READS="$SEES -d p_devices=read -d p_jobs=read"
# Everything but running saved scripts.
MOST="$SEES -d p_devices=write -d p_install=write -d p_restart=write -d p_jobs=write"
lacks() { echo "this key needs the permission $1 at the level $2, and has ${3:-no access to it}"; }
account vera viewer
account omar operator
VK=$(mk vera --data-urlencode "label=the viewer's script" $EVER $READS)
OK=$(mk omar --data-urlencode "label=the operator's script" $EVER $MOST)

echo "1. keys"
check "a key is made and shown once" "$(echo "$VK" | grep -c '^pb_[0-9a-f]\{12\}_[0-9a-f]\{48\}$')" 1
check "the account page lists it, without the key itself" "$(curl -s -b "$DIR/vera" $URL/account | grep -c "the viewer&#39;s script")$(curl -s -b "$DIR/vera" $URL/account | grep -c "$VK")" 10
pb_stored "$DIR/stored"
check "only its hash is kept" "$(grep -c '^{"account":{"name":"vera"' "$DIR/stored")$(grep -c "${VK##*_}" "$DIR/stored")" 10
check "a key with no name is refused" "$(mkc vera -d label= $EVER $READS)" 400
check "the administrator token has no keys" "$(code -b "$JAR" -d "csrf=$CSRF" -d label=x $EVER $READS $URL/account/keys)" 400

echo "2. who gets in"
check "no key is refused, as JSON" "$(curl -s $URL/api/v2/devices | js 'd["error"][:15]')" "send an API key"
check "with the status for it" "$(code $URL/api/v2/devices)" 401
check "a made-up key is refused" "$(apic pb_000000000000_00 /devices)" 401
check "a device's own secret is not a key" "$(apic "$A" /devices)" 401
check "a session cookie is not a key" "$(code -b "$JAR" $URL/api/v2/devices)" 401
check "a real key gets in" "$(apic "$VK" /devices)" 200
check "the API says who you are and what there is" "$(api "$VK" '' | js 'd["you"] + " " + str(len(d["endpoints"]) > 15)')" "vera True"
check "a part that does not exist says so as JSON" "$(api "$VK" /nonsense | js 'd["error"][:21]')" "there is no such part"

echo "3. reading"
check "the devices" "$(api "$VK" /devices | js 'str(len(d)) + " " + d[0]["name"] + " " + str(d[0]["pending"]) + " " + str(d[0]["security_pending"]) + " " + str(d[0]["blocked"])')" "1 web-01 2 2 1"
check "a device whose packages all finished installing says so, and lists none" "$(api "$VK" /devices | js 'str(d[0]["unfinished"]) + " " + str("unfinished_packages" in d[0])')" "0 False"
check "one device, with its updates and what installing each takes" "$(api "$VK" /devices/$AID | js '" ".join(u["name"] + ":" + u.get("installing_takes", "-") for u in d["updates"])')" "curl:routine linux-image-generic:restart held-back:-"
check "and its hardware" "$(api "$VK" /devices/$AID | js 'd["asset"]["serial"]')" ABC1234
check "nothing about a device's secret comes back" "$(api "$VK" /devices/$AID | grep -ci "secret\|$ASECRET\|hash")" 0
check "a device that does not exist is not found" "$(apic "$VK" /devices/ffffffffffff)" 404
check "its software" "$(api "$VK" /devices/$AID/software | js 'len(d)')" 2
check "software by name across devices" "$(api "$VK" '/software?name=openssl' | js 'd[0]["device"] + " " + d[0]["version"]')" "web-01 3.0.13"
check "software with no name asked for is refused with a reason" "$(apic "$VK" /software)" 400
check "the patches, security fixes first" "$(api "$VK" /patches | js 'str(len(d)) + " " + d[0]["devices"][0]["name"] + " " + d[1]["installing_takes"]')" "2 web-01 restart"
check "the overview" "$(api "$VK" /overview | js 'str(d["devices"]) + " " + str(d["updates_pending"]) + " " + str(d["pending_by_what_installing_takes"]["routine"])')" "1 2 1"
check "its counts add up: every device is reporting, not reporting or waiting, and the pending updates are the same number each way they are counted" "$(api "$VK" /overview | js 'str(d["devices"] == d["reporting"] + d["not_reporting"] + d["waiting_for_a_first_report"]) + " " + str(d["updates_pending"] == sum(d["pending_by_kind"].values()) == sum(d["pending_by_what_installing_takes"].values()))')" "True True"
check "the tags" "$(api "$VK" /tags | js 'str(any(t["name"] == "linux" and "web-01" in t["devices"] for t in d))')" True
check "the activity record" "$(api "$VK" '/activity?limit=3' | js 'len(d)')" 3
check "no jobs yet" "$(api "$VK" /jobs | js 'len(d)')" 0
check "a list comes a page at a time, with its whole size and where the rest is" "$(curl -s -D - -o /dev/null --max-time 10 -H "Authorization: Bearer $VK" "$URL/api/v2/patches?limit=1" | tr -d '\r' | grep -i '^link:\|^x-total-count:' | sort | tr '\n' ' ')" 'Link: </api/v2/patches?after=1&limit=1>; rel="next" X-Total-Count: 2 '
check "the page it names holds the rest" "$(api "$VK" '/patches?after=1&limit=1' | js 'len(d)')" 1
check "and names no page after it" "$(curl -s -D - -o /dev/null --max-time 10 -H "Authorization: Bearer $VK" "$URL/api/v2/patches?after=1&limit=1" | grep -ci '^link:')" 0
check "the patches by a piece of a name, whatever the case" "$(api "$VK" '/patches?name=CUR' | js '" ".join(u["name"] for u in d)')" curl
check "a name no update has gives an empty list" "$(api "$VK" '/patches?name=no-update-is-called-this' | tr -d ' \n')" "[]"
check "the two pages together are the whole list, in its order" "$( (api "$VK" '/patches?limit=1' | js 'd[0]["name"]'; api "$VK" '/patches?after=1&limit=1' | js 'd[0]["name"]') | tr '\n' ' ')" "$(api "$VK" /patches | js '" ".join(u["name"] for u in d) + " "')"
check "a limit that is not one is refused, and says what one is" "$(api "$VK" '/patches?limit=0' | js 'd["error"]')" "limit is a number from 1 to 5000"

echo "4. doing"
check "a viewer's key may not send work" "$(apic "$VK" /devices/$AID/check -X POST)" 403
check "and is told why" "$(api "$VK" /devices/$AID/check -X POST | js 'd["error"]')" "this key's account has the role viewer, which does not have the permission devices at the level write"
J=$(api "$OK" /devices/$AID/check -X POST | js 'd["job"]')
check "an operator's key starts a check" "$(echo "$J" | grep -c '^[0-9a-f]\{12\}$')" 1
check "the job can be read back" "$(api "$VK" /jobs/$J | js 'd["title"] + " " + str(len(d["runs"]))')" "Check web-01 for updates 1"
check "the record names the person whose key it was" "$(api "$VK" /activity | js 'str(any(e["who"] == "omar" and "Check web-01" in e["what"] for e in d))')" True
check "the record searched by who, whatever the case, and by what" "$(api "$VK" '/activity?who=OMAR&q=check+web-01' | js 'str(len(d) >= 1 and all(e["who"] == "omar" and "Check web-01" in e["what"] for e in d))')" True
check "a search that finds nothing answers an empty list" "$(api "$VK" '/activity?q=nothing-was-ever-called-this' | tr -d ' \n')" "[]"
check "one line of the record says how many there are and where the next is" "$(curl -s -D - -o /dev/null --max-time 10 -H "Authorization: Bearer $VK" "$URL/api/v2/activity?limit=1" | tr -d '\r' | grep -ci '^link: </api/v2/activity?after=[0-9]*&limit=1>; rel="next"$\|^x-total-count: [1-9]')" 2
NEXT=$(curl -s -D - -o /dev/null --max-time 10 -H "Authorization: Bearer $VK" "$URL/api/v2/activity?limit=1" | tr -d '\r' | sed -n 's/^[Ll]ink: <\/api\/v2\(.*\)>; rel="next"$/\1/p')
check "the record refuses a number of lines it cannot keep, and says which it can" "$(apic "$VK" '/activity?limit=501')$(apic "$VK" '/activity?limit=0')$(apic "$VK" '/activity?limit=many') $(api "$VK" '/activity?limit=501' | js 'd["error"]')" "400400400 limit is a number from 1 to 500"
check "and five hundred is the most it answers" "$(apic "$VK" '/activity?limit=500')" 200
check "a day that is no day is refused, and a day is not" "$(apic "$VK" '/activity?since=yesterday')$(apic "$VK" "/activity?since=$(date +%F)&until=$(date +%F)") $(api "$VK" '/activity?until=tomorrow' | js 'd["error"]')" "400200 until is a day as 2026-10-08"
check "the line it names is the one before" "$(api "$VK" "$NEXT" | js 'd[0]["what"]')" "$(api "$VK" '/activity?limit=2' | js 'd[1]["what"]')"
I=$(api "$OK" /devices/$AID/install -d '{"updates":"security","only":"routine"}' | js 'd["job"]')
check "an install narrowed to the routine ones" "$(api "$VK" /jobs/$I | js 'd["does"]')" "refresh package lists, then install security updates, only those that need no restart and no person"
check "an install with nothing said to install is refused" "$(apic "$OK" /devices/$AID/install -d '{}')" 400
check "and one narrowed in a way that does not exist" "$(apic "$OK" /devices/$AID/install -d '{"updates":"all","only":"whatever"}')" 400
check "what is not JSON is refused" "$(apic "$OK" /devices/$AID/install -d 'updates=all')" 400
P=$(api "$OK" /jobs -d "{\"title\":\"Nightly\",\"devices\":[\"$AID\"],\"updates\":\"security\",\"only\":\"routine\",\"policy\":true,\"schedule\":\"0 3 * * *\",\"min_age_days\":3,\"exclude\":[\"postgresql*\"]}" | js 'd["job"]')
check "a policy is made" "$(api "$VK" /policies | js 'str(len(d)) + " " + d[0]["title"] + " " + str(d[0]["policy"])')" "1 Nightly True"
check "it is not among the jobs" "$(api "$VK" /jobs | js 'str(any(j["title"] == "Nightly" for j in d))')" False
check "a job for a device that does not exist is refused" "$(apic "$OK" /jobs -d '{"title":"x","devices":["nope"],"updates":"all"}')" 400
check "a job with no title is refused" "$(apic "$OK" /jobs -d "{\"devices\":[\"$AID\"],\"updates\":\"all\"}")" 400
check "a policy is disabled" "$(api "$OK" /jobs/$P/disable -X POST | js 'd["did"]')" disable
check "and says so" "$(api "$VK" /jobs/$P | js 'd["enabled"]')" False
check "approving what is not waiting is refused" "$(apic "$OK" /jobs/$P/approve -X POST)" 400
check "deleting is not in the API" "$(apic "$OK" /jobs/$P/delete -X POST)" 404
check "a job that does not exist is not found" "$(apic "$OK" /jobs/ffffffffffff/run -X POST)" 404
check "the portal's log has a line for each thing a key asked for, refused or not" "$(grep -c 'msg="Request" method=POST path=/api/v2/devices/.*note="key the operator.s script of omar"' "$DIR/data/logs/portal-$(date +%F).log")" 5
check "and never the key" "$(grep -c "${OK##*_}" "$DIR/data/logs/portal-$(date +%F).log")" 0

echo "5. ending a key"
check "a key is revoked" "$(revoke vera "$VK")" 303
check "and no longer gets in" "$(apic "$VK" /devices)" 401
check "an account that is turned off takes its keys with it" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/accounts/omar/disable)$(apic "$OK" /devices)" 303401

echo "6. a key made for less"
LOG=$DIR/data/logs/portal-$(date +%F).log
# A second device, and a tag of its own for each.
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
B=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"db-01\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
BID=${B%.*}
code -H "Authorization: Bearer $B" -H 'Content-Type: application/json' -d '{"hostname":"db-01","os":"linux","arch":"amd64","agent":"0.29.0","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"postgresql-16","current":"16.3-1","target":"16.4-1","security":true,"cves":["CVE-2026-0001"],"severity":"high"}],
 "software":[{"kind":"apt","name":"openssl","version":"3.0.99"},{"kind":"apt","name":"postgresql-16","version":"16.3-1"}]}' $URL/api/v1/report >/dev/null
code -b "$JAR" -d "csrf=$CSRF" -d name=web -d kind=manual $URL/tags >/dev/null
code -b "$JAR" -d "csrf=$CSRF" -d name=db -d kind=manual $URL/tags >/dev/null
code -b "$JAR" -d "csrf=$CSRF" -d tag=web $URL/devices/$AID/tags >/dev/null
code -b "$JAR" -d "csrf=$CSRF" -d tag=db $URL/devices/$BID/tags >/dev/null
account sam operator
account vic viewer
account eve operator
RK=$(mk sam -d 'label=reads' $EVER $READS)
IK=$(mk sam -d 'label=installs' $EVER $READS -d p_install=write)
WK=$(mk sam -d 'label=web only' -d ends=never -d where=tags -d tag=web $SEES -d p_devices=write -d p_jobs=write)
EK=$(mk sam -d 'label=short lived' -d ends=date -d "until=$(date +%F)" -d where=all $READS -d p_install=write)
FK=$(mk sam -d 'label=everything' --data-urlencode 'about=for the nightly run' $EVER $MOST)
check "five keys are made" "$(printf '%s\n' "$RK" "$IK" "$WK" "$EK" "$FK" | grep -c '^pb_[0-9a-f]\{12\}_[0-9a-f]\{48\}$')" 5

echo "6a. making one"
check "a key that does not say which devices is refused" "$(mkc sam -d label=x -d ends=never $READS)" 400
check "one for tags with none chosen is refused" "$(mkc sam -d label=x -d ends=never -d where=tags $READS)" 400
check "one for every device and for tags at once is refused" "$(mkc sam -d label=x $EVER -d tag=web $READS)" 400
check "one for a tag that does not exist is refused" "$(mkc sam -d label=x -d ends=never -d where=tags -d tag=nope $READS)" 400
check "one for chosen devices with none chosen is refused" "$(mkc sam -d label=x -d ends=never -d where=chosen $READS)" 400
check "one for a device that does not exist is refused" "$(mkc sam -d label=x -d ends=never -d where=chosen -d device=ffffffffffff $READS)" 400
check "one for a device given by its name and not its ID is refused" "$(mkc sam -d label=x -d ends=never -d where=chosen -d device=web-01 $READS)" 400
check "one for chosen devices and tags at once is refused" "$(mkc sam -d label=x -d ends=never -d where=chosen -d "device=$AID" -d tag=web $READS)" 400
check "one with no permission is refused" "$(mkc sam -d label=x $EVER)$(mkc sam -d label=x $EVER -d p_devices=none -d p_jobs=none)" 400400
check "one with a permission that does not exist is refused" "$(mkc sam -d label=x $EVER $READS -d p_delete=write)" 400
check "one with a level that does not exist is refused" "$(mkc sam -d label=x $EVER -d p_devices=admin)" 400
check "one that writes where there is only reading is refused" "$(mkc sam -d label=x $EVER -d p_inventory=write)$(mkc sam -d label=x $EVER -d p_activity=write)" 400400
check "one that reads where there is only doing is refused" "$(mkc sam -d label=x $EVER -d p_install=read)" 400
check "one with a permission sent twice is refused" "$(mkc sam -d label=x $EVER -d p_devices=read -d p_devices=write)" 400
check "one that does not say when it ends is refused" "$(mkc sam -d label=x -d where=all $READS)" 400
check "one that ends in a number of days the page does not offer is refused" "$(mkc sam -d label=x -d ends=45 -d where=all $READS)" 400
check "one that ends on a date, with no date, is refused" "$(mkc sam -d label=x -d ends=date -d where=all $READS)" 400
check "one that ends in 30 days and on a date is refused" "$(mkc sam -d label=x -d ends=30 -d "until=$(day 5)" -d where=all $READS)" 400
check "one whose last day has passed is refused" "$(mkc sam -d label=x -d ends=date -d until=2020-01-01 -d where=all $READS)" 400
check "a viewer cannot make a key that writes" "$(mkc vic -d label=x $EVER -d p_devices=write)$(mkc vic -d label=x $EVER -d p_jobs=write)" 400400
check "nothing was made by any of those" "$(curl -s -b "$DIR/sam" $URL/account | grep -c 'keys/[0-9a-f]*/revoke')$(curl -s -b "$DIR/vic" $URL/account | grep -c 'keys/[0-9a-f]*/revoke')" 50
PAGE=$(curl -s -b "$DIR/sam" $URL/account)
ALLREAD='devices: read; jobs: read; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read'
check "the page says what each key has" "$(echo "$PAGE" | grep -c "<summary>$ALLREAD</summary>")$(echo "$PAGE" | grep -c '<summary>devices: read; install: write; jobs: read; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read</summary>')$(echo "$PAGE" | grep -c '<summary>devices: read and write; jobs: read and write; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read</summary>')" 121
check "and lists every permission with its level for every key" "$(echo "$PAGE" | grep -o 'data-permission=' | wc -l | tr -d ' ')" 50
check "no access where it has none" "$(echo "$PAGE" | grep -o '>Installing updates: no access<' | wc -l | tr -d ' ')$(echo "$PAGE" | grep -o '>Installing updates: write<' | wc -l | tr -d ' ')$(echo "$PAGE" | grep -o '>Saved scripts: no access<' | wc -l | tr -d ' ')" 235
check "and the level where it has one" "$(echo "$PAGE" | grep -o '>Devices and their updates: read and write<' | wc -l | tr -d ' ')$(echo "$PAGE" | grep -o '>Devices and their updates: read<' | wc -l | tr -d ' ')$(echo "$PAGE" | grep -o '>Inventory: read<' | wc -l | tr -d ' ')" 235
check "its devices" "$(echo "$PAGE" | grep -c 'data-label="Devices">every device<')$(echo "$PAGE" | grep -c 'data-label="Devices">devices tagged <a href="/?tag=web">web</a><')" 41
check "and its last day" "$(echo "$PAGE" | grep -c 'data-label="Ends">no end<')$(echo "$PAGE" | grep -c "data-label=\"Ends\">$(date +%F)<")" 41
check "its description" "$(echo "$PAGE" | grep -c '<span class="meta">for the nightly run</span>')" 1
check "a key on its last day is marked, none has ended, and none is from an earlier version" "$(echo "$PAGE" | grep -c 'short lived <span class="label warn">ends today</span>')$(echo "$PAGE" | grep -c 'label warn">ends')$(echo "$PAGE" | grep -c 'label danger">ended\|made before keys had')" 110
check "the page says that a key cannot be changed" "$(echo "$PAGE" | grep -c 'cannot be changed after it is made')" 1
FORM=$(echo "$PAGE" | sed -n '/action="\/account\/keys"/,/<\/form>/p')
check "the form is plain fields, with no script in it" "$(echo "$FORM" | grep -c 'name="label"')$(echo "$FORM" | grep -c 'name="about"')$(echo "$FORM" | grep -c 'name="where"')$(echo "$FORM" | grep -c 'name="until" type="date"')$(echo "$FORM" | grep -o 'name="tag" value="web"' | wc -l | tr -d ' ')$(echo "$FORM" | grep -o "name=\"device\" value=\"$AID\"" | wc -l | tr -d ' ')$(echo "$FORM" | grep -ci '<script\|onclick\|onchange')" 1131110
check "it offers 7, 30, 60 and 90 days, a date and no end, with 30 days chosen" "$(echo "$FORM" | grep -o 'name="ends" value="[a-z0-9]*"\( checked\)\?' | tr '\n' ' ')" 'name="ends" value="7" name="ends" value="30" checked name="ends" value="60" name="ends" value="90" name="ends" value="date" name="ends" value="never" '
check "it offers every permission, each starting at no access" "$(echo "$FORM" | grep -c '<select id="p_')$(echo "$FORM" | grep -c '<option value="none" selected>no access</option>')$(echo "$FORM" | grep -c 'selected')" 101010
check "read where there is something to read, and write where there is something to do" "$(echo "$FORM" | grep -c '<option value="read">read</option>')$(echo "$FORM" | grep -c '<option value="write">read and write</option>')$(echo "$FORM" | grep -c '<option value="write">write</option>')" 723
check "scripts is a permission of its own" "$(echo "$FORM" | grep -c 'id="p_scripts"')" 1
VFORM=$(curl -s -b "$DIR/vic" $URL/account | sed -n '/action="\/account\/keys"/,/<\/form>/p')
check "a viewer is offered what can be read, and no write" "$(echo "$VFORM" | grep -c '<select id="p_')$(echo "$VFORM" | grep -c 'value="write"')" 70
check "the record says what a key was given" "$(api "$FK" /activity | js 'str(any(e["who"] == "sam" and e["what"] == "Made the API key \"web only\" with devices: read and write; jobs: read and write; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read, for devices tagged web, until no end" for e in d))')" True
check "and its last day" "$(api "$FK" /activity | js 'str(any(e["what"] == "Made the API key \"short lived\" with devices: read; install: write; jobs: read; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read, for every device, until '"$(date +%F)"'" for e in d))')" True
check "the API tells a key what it is" "$(api "$WK" '' | js 'd["key"]["name"] + " " + " ".join(a + "=" + d["key"]["permissions"][a] for a in ("devices", "install", "restart", "scripts", "jobs", "inventory", "vulnerabilities", "tags", "activity", "overview")) + " " + d["key"]["devices"]["which"] + " " + ",".join(d["key"]["devices"]["tags"]) + " " + str(d["key"]["ends"])')" "web only devices=write install=none restart=none scripts=none jobs=write inventory=read vulnerabilities=read tags=read activity=read overview=read tags web None"
check "and which endpoints it may use" "$(api "$WK" '' | js '" ".join(e["request"].split("/api/v2")[1] + ":" + str(e["allowed"]) for e in d["endpoints"] if e["request"].startswith("POST /api/v2/devices"))')" "/devices/{id}/check:True /devices/{id}/restart:False /devices/{id}/install:False"
check "a description is told back" "$(api "$FK" '' | js 'd["key"]["description"]')" "for the nightly run"

echo "6b. when a key ends"
D7=$(day 7); D30=$(day 30); D60=$(day 60); D90=$(day 90); D45=$(day 45)
P7=$(mk eve -d 'label=seven days' -d ends=7 -d where=all $READS)
P30=$(mk eve -d 'label=thirty days' -d ends=30 -d where=all $READS)
P60=$(mk eve -d 'label=sixty days' -d ends=60 -d where=all $READS)
P90=$(mk eve -d 'label=ninety days' -d ends=90 -d where=all $READS)
PD=$(mk eve -d 'label=a date' -d ends=date -d "until=$D45" -d where=all $READS)
PN=$(mk eve -d 'label=no end' -d ends=never -d where=all $READS)
check "a key for 7, 30, 60 and 90 days, to a date, and with no end" "$(for k in "$P7" "$P30" "$P60" "$P90" "$PD" "$PN"; do api "$k" '' | js 'd["key"]["ends"]'; done | tr '\n' ' ')" "$D7 $D30 $D60 $D90 $D45 None "
check "each works" "$(for k in "$P7" "$P30" "$P60" "$P90" "$PD" "$PN"; do apic "$k" /devices; done)" 200200200200200200
PAGE=$(curl -s -b "$DIR/eve" $URL/account)
check "the page shows each last day" "$(for d in "$D7" "$D30" "$D60" "$D90" "$D45" 'no end'; do echo "$PAGE" | grep -c "data-label=\"Ends\">$d<"; done | tr -d '\n')" 111111
check "and marks the one that ends within seven days, and only it" "$(echo "$PAGE" | grep -c 'seven days <span class="label warn">ends in 7 days</span>')$(echo "$PAGE" | grep -c 'label warn">ends')" 11

echo "6c. what a key may do"
check "a key made to read reads" "$(apic "$RK" /devices)$(apic "$RK" /jobs)$(apic "$RK" /activity)" 200200200
check "it may not check" "$(apic "$RK" /devices/$AID/check -X POST) $(api "$RK" /devices/$AID/check -X POST | js 'd["error"]')" "403 $(lacks devices write 'it at the level read')"
check "nor install" "$(apic "$RK" /devices/$AID/install -d '{"updates":"all"}') $(api "$RK" /devices/$AID/install -d '{"updates":"all"}' | js 'd["error"]')" "403 $(lacks install write)"
check "nor restart" "$(apic "$RK" /devices/$AID/restart -X POST) $(api "$RK" /devices/$AID/restart -X POST | js 'd["error"]')" "403 $(lacks restart write)"
check "nor make a job" "$(apic "$RK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"]}") $(api "$RK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"]}" | js 'd["error"]')" "403 $(lacks jobs write 'it at the level read')"
check "nor run one" "$(apic "$RK" /jobs/$P/run -X POST)" 403
check "nor turn one off" "$(apic "$RK" /jobs/$P/disable -X POST)" 403
check "a key made to install installs" "$(apic "$IK" /devices/$AID/install -d '{"updates":"security","only":"routine"}')" 201
check "but not with a restart after" "$(apic "$IK" /devices/$AID/install -d '{"updates":"all","restart":"if-required"}') $(api "$IK" /devices/$AID/install -d '{"updates":"all","restart":"always"}' | js 'd["error"]')" "403 $(lacks restart write)"
check "and does not check, restart or make jobs" "$(apic "$IK" /devices/$AID/check -X POST)$(apic "$IK" /devices/$AID/restart -X POST)$(apic "$IK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"],\"updates\":\"all\"}")" 403403403
check "a refusal is in the log with the key's name and owner, one line for each of the three" "$(grep -c "path=/api/v2/devices/.* status=403 .*note=\"key installs of sam, refused: $(lacks restart write)\"" "$LOG")" 3
check "one line for each" "$(grep -c "note=\"key reads of sam, refused: $(lacks install write)\"" "$LOG")" 2
check "and never the key" "$(grep -c "${IK##*_}\|${RK##*_}" "$LOG")" 0
ALL=$(api "$FK" /jobs -d '{"title":"All of linux","tags":["linux"],"updates":"security","when":"recurring","schedule":"0 3 * * *","restart":"if-required"}' | js 'd["job"]')
DBJ=$(api "$FK" /devices/$BID/check -X POST | js 'd["job"]')
check "a key made for everything does everything" "$(echo "$ALL$DBJ" | grep -c '^[0-9a-f]\{24\}$')" 1
JK=$(mk sam -d 'label=jobs alone' $EVER $SEES -d p_devices=read -d p_jobs=write)
check "a key for jobs alone may not make one that installs" "$(apic "$JK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"],\"updates\":\"all\"}") $(api "$JK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"],\"updates\":\"all\"}" | js 'd["error"]')" "403 $(lacks install write)"
check "nor one that only refreshes, which is writing to devices" "$(api "$JK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"],\"refresh\":true}" | js 'd["error"]')" "$(lacks devices write 'it at the level read')"
check "nor run one that installs and restarts" "$(apic "$JK" /jobs/$ALL/run -X POST)" 403
check "it may turn one off and on again only with what the job does" "$(apic "$JK" /jobs/$ALL/disable -X POST)$(apic "$JK" /jobs/$ALL/enable -X POST)$(apic "$FK" /jobs/$ALL/enable -X POST)" 200403200
check "nothing ran for being refused" "$(api "$FK" /jobs/$ALL | js 'd["times_run"]')" 0
# A job made on the pages can run a saved script. Setting it going through
# the API needs the key to be allowed scripts, whatever else it is allowed.
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=tidy --data-urlencode 'body=true' -d shell=sh -o /dev/null $URL/scripts
TIDY=$(get /scripts | sed -n 's/.*href="\/scripts?edit=\([0-9a-f]*\)">tidy<.*/\1/p' | head -1)
curl -s -b "$JAR" -d "csrf=$CSRF" -d 'title=Tidy up' -d "device=$AID" -d "pre_script=$TIDY" -d mode=none -d when=recurring -d 'cron=0 4 * * *' -d reboot=never -o /dev/null $URL/jobs
SJ=$(get /jobs | sed -n 's/.*href="\/jobs\/\([0-9a-f]*\)">Tidy up<.*/\1/p' | head -1)
check "a job with a script step was made on the pages" "$([ -n "$TIDY" ] && [ -n "$SJ" ] && echo yes)" yes
check "a key for jobs alone may not run it, and is told why" "$(apic "$JK" /jobs/$SJ/run -X POST) $(api "$JK" /jobs/$SJ/run -X POST | js 'd["error"]')" "403 $(lacks scripts write)"
NK=$(mk sam -d 'label=all but scripts' $EVER $MOST)
check "nor may a key allowed everything but scripts" "$(apic "$NK" /jobs/$SJ/run -X POST)" 403
SK=$(mk sam -d 'label=jobs and scripts' $EVER -d p_jobs=write -d p_scripts=write)
check "a key allowed scripts may" "$(apic "$SK" /jobs/$SJ/run -X POST)" 200
# What belongs to another area is left out of an answer.
DK=$(mk eve -d 'label=devices alone' $EVER -d p_devices=read)
check "a key for devices alone reads devices and their updates" "$(api "$DK" /devices/$BID | js 'd["name"] + " " + d["updates"][0]["name"]')" "db-01 postgresql-16"
check "without the hardware, which is inventory, or what an update fixes, which is vulnerabilities" "$(api "$DK" /devices/$AID | js 'str("asset" in d)') $(api "$DK" /devices/$BID | grep -c 'CVE-\|fixes\|rated') $(api "$DK" /patches | grep -c 'CVE-\|fixes\|rated')" "False 0 0"
check "a key with those has them" "$(api "$RK" /devices/$AID | js 'd["asset"]["serial"]') $(api "$RK" /devices/$BID | js 'd["updates"][0]["fixes"][0] + " " + d["updates"][0]["rated"]') $(api "$RK" /patches | grep -c 'CVE-2026-0001')" "ABC1234 CVE-2026-0001 high 1"
check "and it reads nothing else, and is told what it lacks" "$(apic "$DK" /jobs)$(apic "$DK" /devices/$AID/software)$(apic "$DK" /vulnerabilities)$(apic "$DK" /tags)$(apic "$DK" /activity)$(apic "$DK" /overview) $(api "$DK" /jobs | js 'd["error"]')" "403403403403403403 $(lacks jobs read)"

echo "6d. a key for some devices only"
CK=$(mk eve -d 'label=one device' -d ends=never -d where=chosen -d "device=$AID" $MOST)
check "a key for chosen devices is made, and the page says how many and names none" "$(echo "$CK" | grep -c '^pb_')$(curl -s -b "$DIR/eve" $URL/account | grep -c 'data-label="Devices"><a href="/?of=key%3a[0-9a-f]*">only 1 chosen device</a><')$(curl -s -b "$DIR/eve" $URL/account | grep -c 'only web-01')" 110
OF=$(curl -s -b "$DIR/eve" $URL/account | sed -n 's/.*data-label="Devices"><a href="\(\/?of=key%3a[0-9a-f]*\)">only 1 chosen.*/\1/p' | head -1)
check "and the count leads to that device on the Devices page" "$(curl -s -b "$DIR/eve" "$URL$OF" | grep -c '<td class="name"><a href="/devices/[0-9a-f]*">web-01</a></td>')$(curl -s -b "$DIR/eve" "$URL$OF" | grep -c '<td class="name"><a href="/devices/')" 11
check "the API tells it which" "$(api "$CK" '' | js 'd["key"]["devices"]["which"] + " " + ",".join(d["key"]["devices"]["ids"])')" "chosen $AID"
check "the devices are its own" "$(api "$WK" /devices | js '",".join(x["name"] for x in d)') $(api "$CK" /devices | js '",".join(x["name"] for x in d)')" "web-01 web-01"
check "and all of them for a key for every device" "$(api "$RK" /devices | js '",".join(x["name"] for x in d)')" db-01,web-01
check "its own device is there" "$(apic "$WK" /devices/$AID)$(apic "$WK" /devices/$AID/software)$(apic "$CK" /devices/$AID)$(apic "$CK" /devices/$AID/software)" 200200200200
check "another does not exist" "$(apic "$WK" /devices/$BID) $(api "$WK" /devices/$BID | js 'd["error"]')" "404 there is nothing with that ID"
check "exactly as one that really does not" "$(api "$WK" /devices/$BID)" "$(api "$WK" /devices/ffffffffffff)"
check "the same for a key for chosen devices" "$(apic "$CK" /devices/$BID) $(api "$CK" /devices/$BID)" "404 $(api "$CK" /devices/ffffffffffff)"
check "nor its software" "$(apic "$WK" /devices/$BID/software)$(apic "$CK" /devices/$BID/software)" 404404
check "software by name is on its devices only" "$(api "$WK" '/software?name=openssl' | js '",".join(x["device"] + ":" + x["version"] for x in d)') $(api "$CK" '/software?name=openssl' | js '",".join(x["device"] + ":" + x["version"] for x in d)')" "web-01:3.0.13 web-01:3.0.13"
check "and on both for a key for every device" "$(api "$RK" '/software?name=openssl' | js 'len(d)')" 2
check "the patches are its devices' only" "$(api "$WK" /patches | js '",".join(sorted(x["name"] for x in d)) + " " + ",".join(sorted({n["name"] for x in d for n in x["devices"]}))')" "curl,linux-image-generic web-01"
check "for a key for chosen devices too" "$(api "$CK" /patches | js '",".join(sorted({n["name"] for x in d for n in x["devices"]}))')" "web-01"
check "and three for a key for every device" "$(api "$RK" /patches | js 'len(d)')" 3
check "the vulnerabilities are its devices' only" "$(api "$WK" /vulnerabilities | grep -c 'CVE-2026-0001\|db-01')$(api "$CK" /vulnerabilities | grep -c 'CVE-2026-0001\|db-01')" 00
check "and the other device's too for a key for every device" "$(api "$RK" /vulnerabilities | js '",".join(x["id"] + ":" + x["devices"][0]["name"] for x in d if x["id"] == "CVE-2026-0001")')" CVE-2026-0001:db-01
for key in "$RK" "$WK"; do
	LISTED=$(api "$key" /vulnerabilities | js '",".join(sorted(x["id"] + ":" + str(len(x["devices"])) for x in d))')
	COUNTED=$(api "$key" '/vulnerabilities?devices=count' | js '",".join(sorted(x["id"] + ":" + str(x["devices_total"]) for x in d))')
	check "asked for counts, a key is told how many devices wait for each fix, the number its list has" "$COUNTED" "$LISTED"
	check "and no device is named in that answer" "$(api "$key" '/vulnerabilities?devices=count' | grep -c '"devices":')" 0
done
check "and the key for every device had something to count" "$(api "$RK" '/vulnerabilities?devices=count' | js 'str(len(d) > 0 and d[0]["devices_total"] > 0)')" True
check "anything else asked of it is refused" "$(apic "$RK" '/vulnerabilities?devices=some')" 400
for key in "$RK" "$WK"; do
	LISTED=$(api "$key" /patches | js '",".join(sorted(x["kind"] + "/" + x["name"] + "/" + x["available"] + ":" + str(len(x["devices"])) for x in d))')
	COUNTED=$(api "$key" '/patches?devices=count' | js '",".join(sorted(x["kind"] + "/" + x["name"] + "/" + x["available"] + ":" + str(x["devices_total"]) for x in d))')
	check "asked for counts, a key is told how many devices need each update, the number its list has" "$COUNTED" "$LISTED"
	check "and no device is named in that answer" "$(api "$key" '/patches?devices=count' | grep -c '"devices":')" 0
done
check "and the key for every device had something to count" "$(api "$RK" '/patches?devices=count' | js 'str(len(d) > 0 and d[0]["devices_total"] > 0)')" True
check "anything else asked of it is refused" "$(apic "$RK" '/patches?devices=some')" 400
check "the overview counts its devices only" "$(api "$WK" /overview | js 'str(d["devices"]) + " " + str(d["updates_pending"]) + " " + str(d["with_security_fixes_pending"])') $(api "$CK" /overview | js 'str(d["devices"]) + " " + str(d["updates_pending"])')" "1 2 1 1 2"
check "and both for a key for every device" "$(api "$RK" /overview | js 'str(d["devices"]) + " " + str(d["updates_pending"])')" "2 3"
check "the tags are the ones its devices carry, with its devices" "$(api "$WK" /tags | js 'str("web" in [t["name"] for t in d]) + " " + str("db" in [t["name"] for t in d]) + " " + ",".join(sorted({n for t in d for n in t["devices"]}))')" "True False web-01"
check "for a key for chosen devices too" "$(api "$CK" /tags | js 'str("web" in [t["name"] for t in d]) + " " + str("db" in [t["name"] for t in d]) + " " + ",".join(sorted({n for t in d for n in t["devices"]}))')" "True False web-01"
check "the activity record is not for it, and it is told why" "$(apic "$WK" /activity) $(api "$WK" /activity | js 'd["error"]')" "403 this key is for devices tagged web only, and the activity record is about every device"
check "nor for a key for chosen devices" "$(apic "$CK" /activity) $(api "$CK" /activity | js 'd["error"]')" "403 this key is for chosen devices only, and the activity record is about every device"
check "the jobs are those on its devices alone" "$(api "$WK" /jobs | js 'str(len(d) > 0) + " " + str(any(j["title"] in ("All of linux", "Check db-01 for updates") for j in d))') $(api "$CK" /jobs | js 'str(len(d) > 0) + " " + str(any(j["title"] in ("All of linux", "Check db-01 for updates") for j in d))')" "True False True False"
check "a key for every device has the others too" "$(api "$RK" /jobs | js 'str(sum(j["title"] in ("All of linux", "Check db-01 for updates") for j in d))')" 2
check "the policies too" "$(api "$WK" /policies | js '",".join(j["title"] for j in d)')" Nightly
check "a job on another device does not exist" "$(apic "$WK" /jobs/$DBJ)$(apic "$WK" /jobs/$ALL)$(apic "$CK" /jobs/$DBJ)$(apic "$CK" /jobs/$ALL)" 404404404404
check "nor to run, turn off or skip" "$(apic "$WK" /jobs/$ALL/run -X POST)$(apic "$WK" /jobs/$ALL/disable -X POST)$(apic "$WK" /jobs/$DBJ/run -X POST)$(apic "$WK" /jobs/$ALL/skip -X POST)$(apic "$CK" /jobs/$ALL/run -X POST)$(apic "$CK" /jobs/$ALL/disable -X POST)" 404404404404404404
check "which changed nothing" "$(api "$FK" /jobs/$ALL | js 'str(d["enabled"]) + " " + str(d["times_run"])')" "True 0"
check "a job's runs name no other device" "$(api "$WK" /jobs/$J | js '",".join(sorted({x["device"] for x in d["runs"]}))')" web-01
check "it may not act on another device" "$(apic "$WK" /devices/$BID/check -X POST)$(apic "$CK" /devices/$BID/check -X POST)$(apic "$CK" /devices/$BID/install -d '{"updates":"all"}')$(apic "$CK" /devices/$BID/restart -X POST)" 404404404404
WJ=$(api "$WK" /devices/$AID/check -X POST | js 'd["job"]')
check "and may on its own" "$(echo "$WJ" | grep -c '^[0-9a-f]\{12\}$')$(apic "$CK" /devices/$AID/check -X POST)" 1201
check "a job a key for tagged devices makes is held to its tags for good" "$(api "$FK" /jobs/$WJ | js 'd["on"]')" "web-01, and only those tagged web"
check "a job naming another device finds no such device" "$(apic "$WK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$BID\"]}") $(api "$WK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$BID\"]}" | js 'd["error"][:30]') $(apic "$CK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$BID\"]}")" "400 there is no device with the ID 400"
check "a job on a tag that reaches another device is refused" "$(apic "$WK" /jobs -d '{"title":"x","tags":["linux"],"refresh":true}') $(api "$WK" /jobs -d '{"title":"x","tags":["linux"],"refresh":true}' | js 'd["error"]')" "403 this key is for devices tagged web only, and this job would reach others"
check "and one that installs, which it may not" "$(apic "$WK" /jobs -d '{"title":"x","tags":["web"],"updates":"all"}')" 403
check "a key for chosen devices makes no job by tag, even a tag only its device carries" "$(apic "$CK" /jobs -d '{"title":"x","tags":["web"],"refresh":true}') $(api "$CK" /jobs -d '{"title":"x","tags":["web"],"refresh":true}' | js 'd["error"]')" "403 this key is for chosen devices only, and this job chooses its devices by tag"
CJ=$(api "$CK" /jobs -d "{\"title\":\"Check the one\",\"devices\":[\"$AID\"],\"refresh\":true,\"when\":\"recurring\",\"schedule\":\"0 5 * * *\"}" | js 'd["job"]')
check "it makes one that names its device, and runs it" "$(api "$CK" /jobs/$CJ | js 'd["on"]') $(api "$CK" /jobs/$CJ/run -X POST | js 'd["did"]') $(api "$FK" /jobs/$CJ | js '",".join(sorted({x["device"] for x in d["runs"]}))')" "web-01 run web-01"
WR=$(api "$WK" /jobs -d '{"title":"Check the web ones","tags":["linux"],"exclude_tags":["db"],"refresh":true,"when":"recurring","schedule":"0 4 * * *"}' | js 'd["job"]')
check "one that stays within its devices is made" "$(api "$WK" /jobs/$WR | js 'd["title"] + " " + str(d["times_run"])')" "Check the web ones 0"
check "and run" "$(api "$WK" /jobs/$WR/run -X POST | js 'd["did"]') $(api "$WK" /jobs/$WR | js 'str(d["times_run"]) + " " + ",".join(x["device"] for x in d["runs"])')" "run 1 web-01"
check "no job reached the other device through this key" "$(api "$FK" /jobs/$WR | js '",".join(sorted({x["device"] for x in d["runs"]}))')" web-01
# The other device stops carrying what kept the job from it: the job is still held to web.
code -b "$JAR" -d "csrf=$CSRF" $URL/devices/$BID/tags >/dev/null
check "a job made by such a key never reaches a device outside its tags, whoever runs it" "$(api "$FK" /jobs/$WR/run -X POST | js 'd["did"]') $(api "$FK" /jobs/$WR | js 'str(d["times_run"]) + " " + ",".join(sorted({x["device"] for x in d["runs"]}))')" "run 2 web-01"
# Its own device stops carrying its tag: the key has no devices.
code -b "$JAR" -d "csrf=$CSRF" $URL/devices/$AID/tags >/dev/null
check "a device that loses the tag is gone for the key" "$(api "$WK" /devices | js 'len(d)')$(apic "$WK" /devices/$AID)$(apic "$WK" /devices/$AID/check -X POST)" 0404404
check "and so is everything about it" "$(api "$WK" /patches | js 'len(d)')$(api "$WK" /overview | js 'd["devices"]')$(api "$WK" '/software?name=openssl' | js 'len(d)')" 000
check "a chosen device stays its key's, whatever its tags" "$(api "$CK" /devices | js '",".join(x["name"] for x in d)')" web-01
code -b "$JAR" -d "csrf=$CSRF" -d tag=web $URL/devices/$AID/tags >/dev/null
check "and back with the tag" "$(api "$WK" /devices | js 'len(d)')" 1
# The other device is given the tag: it joins the tagged key's devices, and never the chosen key's.
code -b "$JAR" -d "csrf=$CSRF" -d tag=web $URL/devices/$BID/tags >/dev/null
check "a device given the tag is the tagged key's from then on, and not the chosen key's" "$(api "$WK" /devices | js '",".join(x["name"] for x in d)') $(api "$CK" /devices | js '",".join(x["name"] for x in d)') $(apic "$CK" /devices/$BID)" "db-01,web-01 web-01 404"
code -b "$JAR" -d "csrf=$CSRF" $URL/devices/$BID/tags >/dev/null
check "and gone again without it" "$(api "$WK" /devices | js '",".join(x["name"] for x in d)')" web-01

echo "6e. the owner's role"
check "the owner is made a viewer" "$(code -b "$JAR" -d "csrf=$CSRF" -d role=viewer $URL/accounts/sam/role)" 303
check "the key reads only from then on, and says why" "$(apic "$IK" /devices)$(apic "$IK" /devices/$AID/install -d '{"updates":"all"}') $(api "$IK" /devices/$AID/install -d '{"updates":"all"}' | js 'd["error"]')" "200403 this key's account has the role viewer, which does not have the permission install at the level write"
check "every key of theirs" "$(apic "$FK" /devices/$AID/check -X POST)$(apic "$FK" /jobs/$ALL/run -X POST)$(apic "$WK" /devices/$AID/check -X POST)" 403403403
check "the API tells the key what it has at that moment" "$(api "$FK" '' | js '" ".join(a + "=" + d["key"]["permissions"][a] for a in ("devices", "install", "restart", "jobs", "inventory"))')" "devices=read install=none restart=none jobs=read inventory=read"
check "the owner is an operator again" "$(code -b "$JAR" -d "csrf=$CSRF" -d role=operator $URL/accounts/sam/role)" 303
check "and the key does again what it was made for, and no more" "$(apic "$IK" /devices/$AID/install -d '{"updates":"all"}')$(apic "$IK" /devices/$AID/check -X POST)" 201403
check "and is told so" "$(api "$FK" '' | js '" ".join(a + "=" + d["key"]["permissions"][a] for a in ("devices", "install", "restart", "jobs"))')" "devices=write install=write restart=write jobs=write"

echo "6f. a key that has ended, and keys kept as earlier versions kept them"
check "a key works on its last day" "$(apic "$EK" /devices)" 200
# The portal is backed up and stopped, the backup changed, and the changed
# backup restored into a new database that the portal is then started on.
# Five keys are written as the earlier versions kept them, one of each kind:
# with no scope at all, made to read, made for one action, made for tagged
# devices, and made with a last day, which becomes yesterday. One key of
# today's kind ends yesterday.
pb_stored "$DIR/moved"
kill "$PID"
wait "$PID" 2>/dev/null
YESTERDAY=$(day -1)
python3 -I - "$DIR/moved" "$YESTERDAY" <<'EOF'
import json, sys
path, yesterday = sys.argv[1], sys.argv[2]
lines = [json.loads(line) for line in open(path)]
accounts = {line["account"]["name"]: line["account"] for line in lines if "account" in line}
before = {
    "everything": {},
    "reads": {"scoped": True},
    "installs": {"scoped": True, "may": ["install"]},
    "web only": {"scoped": True, "may": ["check", "jobs"], "tags": ["web"]},
    "short lived": {"scoped": True, "may": ["install"], "until": yesterday},
}
changed = 0
for key in accounts["sam"]["keys"]:
    if key["label"] in before:
        del key["scope"]
        key.pop("about", None)
        key.update(before[key["label"]])
        changed += 1
for key in accounts["eve"]["keys"]:
    if key["label"] == "seven days":
        key["scope"]["until"] = yesterday
        changed += 1
assert changed == 6, changed
open(path, "w").write("".join(json.dumps(line) + "\n" for line in lines))
EOF
check "the backup was changed" "$?$(grep -c '"scoped"' "$DIR/moved")" 01
pb_database
check "the changed backup is restored into a new database" "$("$PB" portal restore "$DIR/moved" >"$DIR/restore.out" 2>&1; echo $?)" 0
boot
check "and the browsers that were signed in still are" "$(code -b "$JAR" $URL/accounts)" 200
check "a key past its last day is refused, and says when it ended" "$(apic "$EK" /devices) $(api "$EK" /devices | js 'd["error"]')" "403 this key ended on $YESTERDAY"
check "for everything" "$(apic "$EK" '')$(apic "$EK" /devices/$AID/install -d '{"updates":"all"}')$(apic "$EK" /jobs)" 403403403
check "which is in the log with its name and owner" "$(grep -c "note=\"key short lived of sam, refused: this key ended on $YESTERDAY\"" "$LOG")" 5
check "and never the key" "$(grep -c "${EK##*_}" "$LOG")" 0
check "a key of today's kind ends the same way" "$(apic "$P7" /devices) $(api "$P7" '' | js 'd["error"]') $(apic "$P30" /devices)" "403 this key ended on $YESTERDAY 200"
PAGE=$(curl -s -b "$DIR/sam" $URL/account)
check "the page marks it as ended" "$(echo "$PAGE" | grep -c 'short lived <span class="label danger">ended</span>')" 1
check "and only it" "$(echo "$PAGE" | grep -c 'label danger">ended')$(curl -s -b "$DIR/eve" $URL/account | grep -c 'seven days <span class="label danger">ended</span>')" 11
check "a key from before scopes still works: reading everything" "$(api "$FK" /devices | js 'len(d)')$(apic "$FK" /activity)$(apic "$FK" /overview)$(apic "$FK" /tags)$(apic "$FK" /vulnerabilities)$(apic "$FK" "/devices/$AID/software")$(apic "$FK" /jobs)$(apic "$FK" /patches) $(api "$FK" /devices/$AID | js 'd["asset"]["serial"]')" "2200200200200200200200 ABC1234"
check "and doing all its owner may, running a saved script among it" "$(apic "$FK" /devices/$BID/check -X POST)$(apic "$FK" /devices/$AID/install -d '{"updates":"all","restart":"if-required"}')$(apic "$FK" /devices/$AID/restart -X POST)$(apic "$FK" /jobs/$ALL/disable -X POST)$(apic "$FK" /jobs/$SJ/run -X POST)" 201201201200200
check "it is told what it has in today's terms" "$(api "$FK" '' | js '" ".join(a + "=" + d["key"]["permissions"][a] for a in ("devices", "install", "restart", "scripts", "jobs", "inventory", "vulnerabilities", "tags", "activity", "overview")) + " " + d["key"]["devices"]["which"] + " " + str(d["key"]["ends"])')" "devices=write install=write restart=write scripts=write jobs=write inventory=read vulnerabilities=read tags=read activity=read overview=read all None"
check "the page shows it so, and says how it was made" "$(echo "$PAGE" | grep -c '<summary>devices: read and write; install: write; restart: write; scripts: write; jobs: read and write; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read</summary>')$(echo "$PAGE" | grep -c 'made before keys had a scope: it does everything you may do')" 11
check "a key made to read still reads everything, and does nothing" "$(apic "$RK" /devices)$(apic "$RK" /jobs)$(apic "$RK" /activity)$(apic "$RK" /overview)$(apic "$RK" /tags)$(apic "$RK" /vulnerabilities)$(apic "$RK" "/devices/$AID/software")$(apic "$RK" /patches) $(apic "$RK" /devices/$AID/check -X POST)$(apic "$RK" /devices/$AID/install -d '{"updates":"all"}')$(apic "$RK" /devices/$AID/restart -X POST)$(apic "$RK" /jobs/$ALL/disable -X POST) $(api "$RK" /devices/$AID/check -X POST | js 'd["error"]')" "200200200200200200200200 403403403403 $(lacks devices write 'it at the level read')"
check "a key made to install still installs, and does nothing else" "$(apic "$IK" /devices/$AID/install -d '{"updates":"security"}')$(apic "$IK" /devices/$AID/install -d '{"updates":"all","restart":"always"}')$(apic "$IK" /devices/$AID/check -X POST)$(apic "$IK" /jobs/$ALL/disable -X POST)$(apic "$IK" /activity)" 201403403403200
check "a key made for tagged devices still has those only, checks and works with jobs" "$(api "$WK" /devices | js '",".join(x["name"] for x in d)') $(apic "$WK" /devices/$BID)$(apic "$WK" /devices/$AID/check -X POST)$(apic "$WK" /jobs/$WR/run -X POST)$(apic "$WK" /devices/$AID/install -d '{"updates":"all"}')$(apic "$WK" /activity)" "web-01 404201200403403"
check "it is told what it has in today's terms" "$(api "$WK" '' | js '" ".join(a + "=" + d["key"]["permissions"][a] for a in ("devices", "install", "restart", "scripts", "jobs", "inventory", "vulnerabilities", "tags", "activity", "overview")) + " " + d["key"]["devices"]["which"] + " " + ",".join(d["key"]["devices"]["tags"])')" "devices=write install=none restart=none scripts=none jobs=write inventory=read vulnerabilities=read tags=read activity=read overview=read tags web"
check "the page says how those four were made, and shows what each has" "$(echo "$PAGE" | grep -c 'made before keys had permissions: it reads everything, and does what is listed')$(echo "$PAGE" | grep -c "<summary>$ALLREAD</summary>")$(echo "$PAGE" | grep -c 'data-label="Devices">devices tagged <a href="/?tag=web">web</a><')" 411
check "the keys made in today's way are kept as they were" "$(apic "$JK" /jobs/$ALL/enable -X POST)$(apic "$SK" /devices)$(api "$CK" /devices | js 'len(d)')$(apic "$DK" /jobs)" 4034031403
# Making a key writes the file again: every key is then kept in today's way.
LK=$(mk sam -d 'label=made later' $EVER -d p_overview=read)
check "a key made afterward works" "$(apic "$LK" /overview)$(apic "$LK" /devices)" 200403
pb_stored "$DIR/stored"
check "every key is then kept in today's way" "$(grep '^{"account":' "$DIR/stored" | grep -c '"scoped"\|"may"') $(grep '^{"account":' "$DIR/stored" | python3 -I -c 'import json,sys; print(sum("scope" in k and "devices" in k["scope"] for line in sys.stdin for k in json.loads(line)["account"].get("keys") or []))')" "0 18"
kill "$PID"
wait "$PID" 2>/dev/null
boot
check "and read back, each is held to the same" "$(apic "$FK" /devices/$BID/check -X POST)$(apic "$FK" /jobs/$SJ/run -X POST)$(apic "$RK" /activity)$(apic "$RK" /devices/$AID/check -X POST)$(apic "$IK" /devices/$AID/install -d '{"updates":"security"}')$(apic "$IK" /devices/$AID/restart -X POST)$(api "$WK" /devices | js 'len(d)')$(apic "$WK" /devices/$BID)$(apic "$WK" /activity)$(apic "$EK" /devices)" 2012002004032014031404403403
check "and still says how it was made" "$(curl -s -b "$DIR/sam" $URL/account | grep -c 'made before keys had')" 5

echo "7. every endpoint, with a key of each single permission at each level"
account pat operator
MJ=$(api "$FK" /jobs -d "{\"title\":\"Does nothing\",\"devices\":[\"$AID\"],\"when\":\"recurring\",\"schedule\":\"0 6 * * *\"}" | js 'd["job"]')
check "a job that does nothing to its devices is there to act on" "$(echo "$MJ" | grep -c '^[0-9a-f]\{12\}$')" 1
cat >"$DIR/matrix.py" <<'EOF'
import json, sys, urllib.error, urllib.request
url, key, area, level, device, job = sys.argv[1:7]
# Each endpoint with the area it belongs to, the level it needs there, and
# the statuses that mean it was let through.
endpoints = [
    ("GET", "", "key", "read", (200,)),
    ("GET", "/overview", "overview", "read", (200,)),
    ("GET", "/devices", "devices", "read", (200,)),
    ("GET", "/devices/" + device, "devices", "read", (200,)),
    ("GET", "/patches", "devices", "read", (200,)),
    ("GET", "/devices/" + device + "/software", "inventory", "read", (200,)),
    ("GET", "/software?name=openssl", "inventory", "read", (200,)),
    ("GET", "/security-settings", "inventory", "read", (200,)),
    ("GET", "/containers", "inventory", "read", (200,)),
    ("GET", "/devices/" + device + "/containers", "inventory", "read", (200,)),
    ("GET", "/vulnerabilities", "vulnerabilities", "read", (200,)),
    ("GET", "/jobs", "jobs", "read", (200,)),
    ("GET", "/policies", "jobs", "read", (200,)),
    ("GET", "/jobs/" + job, "jobs", "read", (200,)),
    ("GET", "/tags", "tags", "read", (200,)),
    ("GET", "/activity", "activity", "read", (200,)),
    ("POST", "/devices/" + device + "/check", "devices", "write", (201,)),
    ("POST", "/devices/" + device + "/install", "install", "write", (201,)),
    ("POST", "/devices/" + device + "/restart", "restart", "write", (201,)),
    ("POST", "/jobs", "jobs", "write", (201,)),
    ("POST", "/jobs/" + job + "/run", "jobs", "write", (200,)),
    ("POST", "/jobs/" + job + "/disable", "jobs", "write", (200,)),
    ("POST", "/jobs/" + job + "/enable", "jobs", "write", (200,)),
    # Nothing waits for approval: let through, these say so with 400.
    ("POST", "/jobs/" + job + "/approve", "jobs", "write", (400,)),
    ("POST", "/jobs/" + job + "/skip", "jobs", "write", (400,)),
]
rank = {"read": 1, "write": 2}
wrong = []
for method, path, needs, at, through in endpoints:
    body = None
    if method == "POST":
        body = b'{"updates": "security"}' if path.endswith("/install") else json.dumps({"title": "x", "devices": [device]}).encode()
    request = urllib.request.Request(url + path, data=body, method=method, headers={"Authorization": "Bearer " + key})
    try:
        with urllib.request.urlopen(request, timeout=10) as answer:
            status, said = answer.status, answer.read()
    except urllib.error.HTTPError as err:
        status, said = err.code, err.read()
    allowed = needs == "key" or (needs == area and rank[level] >= rank[at])
    if allowed:
        if status not in through:
            wrong.append("%s %s: %d %s" % (method, path, status, said[:120]))
        continue
    has = "it at the level " + level if needs == area else "no access to it"
    want = "this key needs the permission %s at the level %s, and has %s" % (needs, at, has)
    if status != 403 or json.loads(said).get("error") != want:
        wrong.append("%s %s: %d %s, want 403 %s" % (method, path, status, said[:160], want))
for line in wrong:
    print(line, file=sys.stderr)
print("%d wrong of %d" % (len(wrong), len(endpoints)))
EOF
for grant in devices=read devices=write install=write restart=write scripts=write jobs=read jobs=write inventory=read vulnerabilities=read tags=read activity=read overview=read; do
	K=$(mk pat -d "label=only $grant" $EVER -d "p_$grant")
	check "a key with only $grant" "$(python3 -I "$DIR/matrix.py" "$URL/api/v2" "$K" "${grant%=*}" "${grant#*=}" "$AID" "$MJ" 2>"$DIR/wrong"; head -5 "$DIR/wrong")" "0 wrong of 25"
	check "it is revoked" "$(revoke pat "$K")" 303
done

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
