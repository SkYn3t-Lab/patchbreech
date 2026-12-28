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
check "and lists every permission with its level for every key" "$(echo "$PAGE" | grep -o 'data-permission=' | wc -l | tr -d ' ')" 80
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
check "it offers every permission, each starting at no access" "$(echo "$FORM" | grep -c '<select id="p_')$(echo "$FORM" | grep -c '<option value="none" selected>no access</option>')$(echo "$FORM" | grep -c 'selected')" 111111
check "read where there is something to read, and write where there is something to do" "$(echo "$FORM" | grep -c '<option value="read">read</option>')$(echo "$FORM" | grep -c '<option value="write">read and write</option>')$(echo "$FORM" | grep -c '<option value="write">write</option>')" 952
check "scripts is a permission of its own" "$(echo "$FORM" | grep -c 'id="p_scripts"')" 1
VFORM=$(curl -s -b "$DIR/vic" $URL/account | sed -n '/action="\/account\/keys"/,/<\/form>/p')
check "a viewer is offered what can be read, and no write" "$(echo "$VFORM" | grep -c '<select id="p_')$(echo "$VFORM" | grep -c 'value="write"')" 90
check "the record says what a key was given" "$(api "$FK" /activity | js 'str(any(e["who"] == "sam" and e["what"] == "Made the API key \"web only\" with devices: read and write; jobs: read and write; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read, for devices tagged web, until no end" for e in d))')" True
check "and its last day" "$(api "$FK" /activity | js 'str(any(e["what"] == "Made the API key \"short lived\" with devices: read; install: write; jobs: read; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read, for every device, until '"$(date +%F)"'" for e in d))')" True
check "the API tells a key what it is" "$(api "$WK" '' | js 'd["key"]["name"] + " " + " ".join(a + "=" + d["key"]["permissions"][a] for a in ("devices", "install", "restart", "scripts", "jobs", "inventory", "vulnerabilities", "tags", "activity", "overview")) + " " + d["key"]["devices"]["which"] + " " + ",".join(d["key"]["devices"]["tags"]) + " " + str(d["key"]["ends"])')" "web only devices=write install=none restart=none scripts=none jobs=write inventory=read vulnerabilities=read tags=read activity=read overview=read tags web None"
check "and which endpoints it may use" "$(api "$WK" '' | js '" ".join(e["request"].split("/api/v2")[1] + ":" + str(e["allowed"]) for e in d["endpoints"] if e["request"].startswith("POST /api/v2/devices"))')" "/devices/{id}/check:True /devices/{id}/restart:False /devices/{id}/install:False /devices/{id}/end:False"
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
check "the page shows it so, and says how it was made" "$(echo "$PAGE" | grep -c '<summary>devices: read and write; install: write; restart: write; scripts: read and write; jobs: read and write; inventory: read; vulnerabilities: read; tags: read; activity: read; overview: read</summary>')$(echo "$PAGE" | grep -c 'made before keys had a scope: it does everything you may do')" 11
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
    ("GET", "/metrics", "overview", "read", (200,)),
    ("GET", "/devices", "devices", "read", (200,)),
    ("GET", "/devices/" + device, "devices", "read", (200,)),
    ("GET", "/patches", "devices", "read", (200,)),
    ("GET", "/devices/" + device + "/software", "inventory", "read", (200,)),
    ("GET", "/software?name=openssl", "inventory", "read", (200,)),
    ("GET", "/containers", "inventory", "read", (200,)),
    ("GET", "/devices/" + device + "/containers", "inventory", "read", (200,)),
    ("GET", "/vulnerabilities", "vulnerabilities", "read", (200,)),
    ("GET", "/jobs", "jobs", "read", (200,)),
    ("GET", "/policies", "jobs", "read", (200,)),
    ("GET", "/jobs/" + job, "jobs", "read", (200,)),
    ("GET", "/tags", "tags", "read", (200,)),
    ("GET", "/activity", "activity", "read", (200,)),
    ("GET", "/patching-times", "overview", "read", (200,)),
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
    # There is no such run: let through, this says so with 404.
    ("POST", "/runs/nothing/cancel", "jobs", "write", (404,)),
    # A tag is made, put on the device and deleted again.
    ("POST", "/tags", "tags", "write", (201,)),
    ("POST", "/tags/fresh/devices", "tags", "write", (200,)),
    ("DELETE", "/tags/fresh", "tags", "write", (200,)),
    # There is no such tag any more: let through, this says so with 404.
    ("PUT", "/tags/fresh", "tags", "write", (404,)),
    # There is no such tag: let through, this says so with 400.
    ("PUT", "/devices/" + device + "/tags", "tags", "write", (400,)),
    # These keys are an operator's, who may not add or end devices, so none
    # of them is ever let through; section 10 asks them as an admin.
    ("POST", "/devices/" + device + "/end", "enrollment", "write", ()),
    ("GET", "/enrollment-tokens", "enrollment", "write", ()),
    ("POST", "/enrollment-tokens", "enrollment", "write", ()),
    ("DELETE", "/enrollment-tokens/000000000000", "enrollment", "write", ()),
    # What an administrator arranges. Reading it is let through; a
    # request that names nothing or says too little says so.
    ("GET", "/scripts", "scripts", "read", (200,)),
    ("GET", "/scripts/nothing", "scripts", "read", (404,)),
    ("GET", "/held", "devices", "read", (200,)),
    ("GET", "/software-rules", "inventory", "read", (200,)),
    ("GET", "/package-checks", "scripts", "read", (200,)),
    ("GET", "/vendor-releases", "scripts", "read", (200,)),
    ("POST", "/package-checks", "scripts", "write", (400,)),
    ("DELETE", "/package-checks/nothing", "scripts", "write", (404,)),
    ("POST", "/package-checks/nothing/run", "scripts", "write", (404,)),
    ("POST", "/vendor-releases", "scripts", "write", (400,)),
    ("PUT", "/vendor-releases/nothing", "scripts", "write", (404,)),
    ("DELETE", "/vendor-releases/nothing", "scripts", "write", (404,)),
    # Writing scripts and changing what is held or ruled are no
    # operator's either; section 11 asks them as an admin.
    ("POST", "/scripts", "script-editing", "write", ()),
    ("PUT", "/scripts/nothing", "script-editing", "write", ()),
    ("DELETE", "/scripts/nothing", "script-editing", "write", ()),
    ("POST", "/held", "settings", "write", ()),
    ("DELETE", "/held/nothing", "settings", "write", ()),
    ("PUT", "/held/nothing", "settings", "write", ()),
    ("POST", "/software-rules", "settings", "write", ()),
    ("DELETE", "/software-rules/nothing", "settings", "write", ()),
    # The settings and the logs are an administrator's as well; section
    # 12 asks them as one.
    ("GET", "/settings", "settings", "read", ()),
    ("GET", "/setup", "settings", "read", ()),
    ("PUT", "/setup", "settings", "write", ()),
    ("PUT", "/settings/log_days", "settings", "write", ()),
    ("POST", "/settings/reset", "settings", "write", ()),
    ("POST", "/settings/mail-test", "settings", "write", ()),
    ("GET", "/logs", "logs", "read", ()),
    # Reports are an operator's too. One that says too little or names
    # nothing says so.
    ("GET", "/reports", "reports", "read", (200,)),
    ("POST", "/reports", "reports", "write", (400,)),
    ("POST", "/reports/nothing/now", "reports", "write", (404,)),
    ("DELETE", "/reports/nothing", "reports", "write", (404,)),
    # Accounts, roles and sign-in providers are an administrator's as
    # well; section 13 asks them as one.
    ("GET", "/accounts", "accounts", "read", ()),
    ("POST", "/accounts", "accounts", "write", ()),
    ("POST", "/accounts/nobody/disable", "accounts", "write", ()),
    ("POST", "/accounts/sign-out", "accounts", "write", ()),
    ("PUT", "/accounts/nobody/password", "accounts", "write", ()),
    ("DELETE", "/accounts/nobody", "accounts", "write", ()),
    ("GET", "/roles", "accounts", "read", ()),
    ("POST", "/roles", "accounts", "write", ()),
    ("PUT", "/roles/nothing", "accounts", "write", ()),
    ("DELETE", "/roles/nothing", "accounts", "write", ()),
    ("GET", "/sign-in-providers", "settings", "read", ()),
    ("POST", "/sign-in-providers", "settings", "write", ()),
    ("PUT", "/sign-in-providers/nothing", "settings", "write", ()),
    ("DELETE", "/sign-in-providers/nothing", "settings", "write", ()),
    ("GET", "/sign-in-providers/nothing/accounts", "accounts", "read", ()),
    ("PUT", "/sign-in-providers/nothing/accounts", "accounts", "write", ()),
    ("DELETE", "/sign-in-providers/nothing/accounts", "accounts", "write", ()),
    ("GET", "/webhooks", "settings", "read", ()),
    ("POST", "/webhooks", "settings", "write", ()),
    ("PUT", "/webhooks/nothing", "settings", "write", ()),
    ("POST", "/webhooks/nothing/test", "settings", "write", ()),
    ("DELETE", "/webhooks/nothing", "settings", "write", ()),
]
bodies = {"/tags": {"name": "fresh"}, "/tags/fresh/devices": {"devices": [device], "on": True}, "/devices/" + device + "/tags": {"tags": ["no-such-tag"]}}
rank = {"read": 1, "write": 2}
wrong = []
for method, path, needs, at, through in endpoints:
    body = None
    if method != "GET" and path in bodies:
        body = json.dumps(bodies[path]).encode()
    elif method == "POST":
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
    if needs in ("enrollment", "script-editing", "settings", "logs", "accounts"):
        want = "this key's account has the role operator, which does not have the permission %s at the level %s" % (needs, at)
    if status != 403 or json.loads(said).get("error") != want:
        wrong.append("%s %s: %d %s, want 403 %s" % (method, path, status, said[:160], want))
for line in wrong:
    print(line, file=sys.stderr)
print("%d wrong of %d" % (len(wrong), len(endpoints)))
EOF
for grant in devices=read devices=write install=write restart=write scripts=read scripts=write jobs=read jobs=write inventory=read vulnerabilities=read tags=read tags=write activity=read overview=read reports=read reports=write; do
	K=$(mk pat -d "label=only $grant" $EVER -d "p_$grant")
	check "a key with only $grant" "$(python3 -I "$DIR/matrix.py" "$URL/api/v2" "$K" "${grant%=*}" "${grant#*=}" "$AID" "$MJ" 2>"$DIR/wrong"; head -5 "$DIR/wrong")" "0 wrong of 89"
	check "it is revoked" "$(revoke pat "$K")" 303
done

echo "8. from the command line"
RK8=$(mk pat --data-urlencode "label=a terminal that reads" $EVER $READS)
WK8=$(mk pat --data-urlencode "label=a terminal that acts" $EVER $MOST)
printf '%s\n' "$RK8" >"$DIR/reads"
printf '%s\n' "$WK8" >"$DIR/acts"
chmod 600 "$DIR/reads" "$DIR/acts"
cli() { f=$1; shift; "$PB" api "$@" --portal "$URL" --api-key-file "$DIR/$f"; }
check "help lists a command for each request" "$("$PB" api help | grep -c '^  [a-z]')" 88
check "a command says what it takes" "$("$PB" api install-updates --help | head -1 | cut -c1-50)" "patchbreech api install-updates --id ID [--updates"
check "the devices, a page with the size of the list" "$(cli reads list-devices | js 'd["total"]')" "$(api "$RK8" /devices | js 'len(d)')"
check "a whole list, page after page, in its order" "$(cli reads list-patches --limit 1 --all | js '" ".join(u["name"] for u in d)')" "$(api "$RK8" /patches | js '" ".join(u["name"] for u in d)')"
check "one device" "$(cli reads get-device --id $AID | js 'd["name"]')" web-01
check "the API's own description" "$(cli reads openapi | js 'd["openapi"][:3]')" 3.1
check "the portal says it is well, to anybody" "$(curl -s --max-time 10 "$URL/health")" '{"status":"ok"}'
check "a monitoring system is given numbers as text" "$(curl -s --max-time 10 -o "$DIR/numbers" -w '%{http_code} %{content_type}' -H "Authorization: Bearer $RK8" "$URL/api/v2/metrics")" "200 text/plain; version=0.0.4; charset=utf-8"
check "every number is described" "$(grep -c '^# HELP ' "$DIR/numbers")" "$(grep -c '^# TYPE ' "$DIR/numbers")"
check "they are the overview's" "$(grep '^patchbreech_devices_with_updates_pending ' "$DIR/numbers" | cut -d' ' -f2)" "$(api "$RK8" /overview | js 'd["with_updates_pending"]')"
check "the command prints the same number" "$(cli reads metrics | grep '^patchbreech_devices_with_updates_pending ')" "$(grep '^patchbreech_devices_with_updates_pending ' "$DIR/numbers")"
check "no number is given without a key" "$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' "$URL/api/v2/metrics")" 401
cli reads check-device --id $AID >"$DIR/cli-out" 2>"$DIR/cli-err"
check "what a key may not do ends with 1 and prints nothing" "$? $(wc -c <"$DIR/cli-out" | tr -d ' ')" "1 0"
check "and is said in the portal's words" "$(grep -c 'the portal refused this: this key needs the permission devices at the level write' "$DIR/cli-err")" 1
J8=$(cli acts check-device --id $AID | js 'd["job"]')
check "a key that may starts a check, and the job is there" "$(cli acts get-job --id "$J8" | js 'd["id"]')" "$J8"
cli acts install-updates --id $AID --updates everything >/dev/null 2>"$DIR/cli-err"
check "what is typed wrong ends with 2" "$? $(grep -c 'updates is one of' "$DIR/cli-err")" "2 1"
check "the portal and the key may come from the environment" "$(PATCHBREECH_PORTAL=$URL PATCHBREECH_API_KEY_FILE=$DIR/reads "$PB" api overview | js 'd["devices"]')" "$(api "$RK8" /overview | js 'd["devices"]')"
check "the key itself is never an option" "$("$PB" api overview --portal "$URL" --api-key "$RK8" 2>&1 | grep -c 'flag provided but not defined')" 1

echo "9. how often a key asks"
BK=$(mk pat --data-urlencode "label=a busy program" $EVER $READS)
cat >"$DIR/share.py" <<'EOF'
# Asks until the portal says to wait: prints how many requests were answered
# in the minute that filled up, whether it said for how long, and whether an
# answer may be kept.
import sys, urllib.error, urllib.request
answered, wait, kept = 0, "", ""
for i in range(1300):
    r = urllib.request.Request(sys.argv[1] + "/overview", headers={"Authorization": "Bearer " + sys.argv[2]})
    try:
        with urllib.request.urlopen(r, timeout=10) as a:
            kept = a.headers.get("Cache-Control", "")
            a.read()
            answered += 1
    except urllib.error.HTTPError as e:
        if e.code != 429:
            raise
        wait = e.headers.get("Retry-After", "")
        break
print(wait != "" and answered <= 600, wait.isdigit() and 1 <= int(wait) <= 60, kept)
EOF
check "a key past its 600 requests of a minute is told to wait, and for how long" "$(python3 -I "$DIR/share.py" "$URL/api/v2" "$BK")" "True True no-store"
check "another key is not held up by it" "$(apic "$RK8" /overview)" 200
check "and nobody's sign-in is: these were no failed attempts" "$(apic pb_000000000000_00 /overview)" 401

echo "10. changing the fleet"
account ann admin
FK=$(mk ann --data-urlencode "label=a program that arranges the fleet" $EVER -d p_inventory=read -d p_activity=read -d p_devices=write -d p_jobs=write -d p_tags=write -d p_enrollment=write)
printf '%s\n' "$FK" >"$DIR/fleet"
chmod 600 "$DIR/fleet"
check "the help lists the commands that change the fleet" "$("$PB" api help | grep -cE '^  (create-tag|delete-tag|set-device-tags|tag-devices|end-device|list-enrollment-tokens|create-enrollment-token|withdraw-enrollment-token|cancel-run) ')" 9
check "a tag is made" "$(cli fleet create-tag --name site:berlin | js 'd["name"] + " " + str(d["dynamic"])')" "site:berlin False"
check "and one by a rule" "$(cli fleet create-tag --name linux-boxes --by-rule --os linux | js 'd["rule"]')" "every device that runs linux"
cli fleet create-tag --name site:berlin >/dev/null 2>"$DIR/cli-err"
check "a name that is taken ends with 1, in the portal's words" "$? $(grep -c 'there is already a tag called site:berlin' "$DIR/cli-err")" "1 1"
check "a tag goes on a device" "$(cli fleet tag-devices --name site:berlin --devices $AID --on | js 'd["changed"]')" 1
check "the device carries it" "$(api "$FK" /devices/$AID | js '"site:berlin" in d["tags"]')" True
check "a tag by a rule is on the devices it fits by itself" "$(api "$FK" /devices/$AID | js '"linux-boxes" in d["tags"]')" True
check "a device's tags are set whole" "$(cli fleet set-device-tags --id $AID --tags site:berlin | js '" ".join(d["manual"])')" "site:berlin"
check "and an empty list takes all off" "$(cli fleet set-device-tags --id $AID --tags '' | js 'len(d["manual"])')" 0
check "a tag is deleted" "$(cli fleet delete-tag --name site:berlin | js 'd["did"]')" deleted
cli fleet delete-tag --name site:berlin >/dev/null 2>"$DIR/cli-err"
check "one that is not there ends with 1" "$? $(grep -c 'nothing with that ID' "$DIR/cli-err")" "1 1"
check "all of it is in the activity record, under the account's name" "$(api "$FK" '/activity?who=ann' | js 'sum(e["what"] in ("Made tag site:berlin", "Put the tag site:berlin on 1 device", "Deleted tag site:berlin") for e in d)')" 3

TOK=$(cli fleet create-enrollment-token --label "the Berlin site" --uses 2 --hours 1 | js 'd["token"]')
check "a token for adding devices is answered once" "${#TOK}" 32
TID=$(cli fleet list-enrollment-tokens --all | js '[t["id"] for t in d if t.get("label") == "the Berlin site"][0]')
check "the list of tokens never holds one" "$(cli fleet list-enrollment-tokens --all | grep -c "$TOK")" 0
B=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$TOK\",\"hostname\":\"berlin-01\"}" $URL/api/v1/enroll | sed -n 's/.*"id":"\([0-9a-f]*\)".*/\1/p')
check "a machine joins with it" "$(api "$FK" /devices/$B | js 'd["name"]')" berlin-01
check "and is counted" "$(cli fleet list-enrollment-tokens --all | js '[t["used"] for t in d if t["id"] == "'$TID'"][0]')" 1
check "the token is withdrawn" "$(cli fleet withdraw-enrollment-token --id $TID | js 'd["did"]')" withdrawn
check "and adds no machine any more" "$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$TOK\",\"hostname\":\"berlin-02\"}" $URL/api/v1/enroll | grep -c '"secret"')" 0
check "a device's access is ended" "$(cli fleet end-device --id $B | js 'd["did"]')" ended
check "and its record says so" "$(api "$FK" /devices/$B | js 'd["access_ended"]')" True

check "a command writes the token to a file when told to, and prints none" "$(cli fleet create-enrollment-token --label "to a file" --file "$DIR/cli.token" | js '"token" in d') $(wc -c <"$DIR/cli.token" | tr -d ' ') $(stat -c %a "$DIR/cli.token")" "False 33 600"

J10=$(cli fleet check-device --id $AID | js 'd["job"]')
R10=$(cli fleet get-job --id "$J10" | js 'd["runs"][0]["id"]')
check "a waiting run is called off" "$(cli fleet cancel-run --id "$R10" | js 'd["did"]')" canceled
check "and the job shows it" "$(cli fleet get-job --id "$J10" | js 'd["runs"][0]["state"]')" canceled
cli fleet cancel-run --id "$R10" >/dev/null 2>"$DIR/cli-err"
check "a run cannot be called off twice" "$? $(grep -c 'still waiting' "$DIR/cli-err")" "1 1"

LK=$(mk ann --data-urlencode "label=for some devices only" -d ends=never -d where=chosen -d "device=$AID" -d p_tags=write -d p_enrollment=write -d p_devices=read)
check "a key for some devices only changes no tag" "$(apic "$LK" /tags -d '{"name":"x"}')$(apic "$LK" /devices/$AID/tags -X PUT -d '{"tags":[]}')" 403403
check "and makes and reads no token" "$(apic "$LK" /enrollment-tokens -d '{}')$(apic "$LK" /enrollment-tokens)" 403403
check "an operator has no key that adds devices" "$(mkc sam -d label=x $EVER -d p_enrollment=write)" 400

echo "11. what an administrator arranges"
MK=$(mk ann --data-urlencode "label=a program that arranges" $EVER -d p_scripts=write -d p_script-editing=write -d p_settings=write -d p_devices=read -d p_inventory=read -d p_activity=read)
printf '%s\n' "$MK" >"$DIR/arranges"
chmod 600 "$DIR/arranges"
check "the help lists the commands that arrange" "$("$PB" api help | grep -cE '^  (list-scripts|get-script|create-script|update-script|delete-script|list-held|hold-updates|release-hold|list-software-rules|create-software-rule|delete-software-rule|list-package-checks|create-package-check|delete-package-check|run-package-check|list-vendor-releases|create-vendor-release|update-vendor-release|delete-vendor-release) ')" 19
SID=$(cli arranges create-script --name "is nginx up" --body 'systemctl is-active nginx' | js 'd["id"]')
check "a script is saved" "$(cli arranges get-script --id "$SID" | js 'd["name"] + " " + d["shell"] + " " + d["body"]')" "is nginx up sh systemctl is-active nginx"
check "the list has it without its text" "$(cli arranges list-scripts --all | js '[("body" in s) for s in d if s["id"] == "'$SID'"]')" "[False]"
check "it is changed" "$(cli arranges update-script --id "$SID" --name "is nginx up" --body 'systemctl is-active --quiet nginx' | js 'd["id"] == "'$SID'"') $(cli arranges get-script --id "$SID" | js 'd["body"]')" "True systemctl is-active --quiet nginx"
cli arranges create-script --name "bad shell" --shell fish --body true >/dev/null 2>"$DIR/cli-err"
check "a shell that is none is refused before anything is sent" "$?" 2

HID=$(cli arranges hold-updates --pattern 'nginx*' --why "waits for the vendor" | js 'd["id"]')
check "a name is held" "$(cli arranges list-held --all | js '[h["pattern"] + " " + h["by"] for h in d if h["id"] == "'$HID'"]')" "['nginx* ann']"
check "and let go" "$(cli arranges release-hold --id "$HID" | js 'd["did"]')" deleted
cli arranges release-hold --id "$HID" >/dev/null 2>"$DIR/cli-err"
check "a hold that is not there ends with 1" "$? $(grep -c 'nothing with that ID' "$DIR/cli-err")" "1 1"

RID=$(cli arranges create-software-rule --name "no telnet" --pattern telnet --must absent | js 'd["id"]')
check "a rule about software is made" "$(cli arranges list-software-rules --all | js '[r["must"] for r in d if r["id"] == "'$RID'"]')" "['absent']"
check "and deleted" "$(cli arranges delete-software-rule --id "$RID" | js 'd["did"]')" deleted

CID=$(cli arranges create-package-check --name "nginx answers" --package nginx --script "$SID" | js 'd["id"]')
check "a check is tied to a package" "$(cli arranges list-package-checks --all | js '[c["package"] + " " + str(c["script"] == "'$SID'") for c in d if c["id"] == "'$CID'"]')" "['nginx True']"
cli arranges delete-script --id "$SID" >/dev/null 2>"$DIR/cli-err"
check "a script that a check runs is not deleted" "$? $(grep -c 'nginx answers' "$DIR/cli-err")" "1 1"
check "the check is sent again" "$(cli arranges run-package-check --id "$CID" | js 'd["did"]')" "sent to its devices"
check "and deleted" "$(cli arranges delete-package-check --id "$CID" | js 'd["did"]')" deleted

VID=$(cli arranges create-vendor-release --name tool --path /usr/local/bin/tool --repo team/tool --file 'tool_{version}.tar.gz' --sum checksums.txt --member tool --tag web | js 'd["id"]')
check "where a program comes from is said" "$(cli arranges list-vendor-releases --all | js '[v["name"] + " " + v["repo"] + " " + v["tag"] + " " + v["by"] for v in d if v["id"] == "'$VID'"]')" "['tool team/tool web ann']"
check "and changed whole" "$(cli arranges update-vendor-release --id "$VID" --name tool --path /opt/tool --repo team/tool --file 'tool_{version}.tar.gz' --sum checksums.txt --member tool | js 'd["path"] + " " + str("tag" in d)')" "/opt/tool False"
check "and deleted" "$(cli arranges delete-vendor-release --id "$VID" | js 'd["did"]')" deleted
check "the script is deleted once nothing runs it" "$(cli arranges delete-script --id "$SID" | js 'd["did"]')" deleted
check "all of it is in the activity record, under the account's name" "$(api "$MK" '/activity?who=ann&limit=200' | js 'sum(("nginx" in e["what"]) or ("telnet" in e["what"]) or ("tool" in e["what"]) for e in d) >= 10')" True

LK2=$(mk ann --data-urlencode "label=arranging for some devices only" -d ends=never -d where=chosen -d "device=$AID" -d p_scripts=write -d p_settings=write -d p_devices=read -d p_inventory=read)
check "a key for some devices only reads and arranges none of it" "$(apic "$LK2" /scripts)$(apic "$LK2" /held)$(apic "$LK2" /software-rules)$(apic "$LK2" /package-checks)$(apic "$LK2" /vendor-releases)$(apic "$LK2" /held -d '{"pattern":"x"}')" 403403403403403403
check "an operator has no key that writes scripts or changes what is arranged" "$(mkc sam -d label=x $EVER -d p_script-editing=write)$(mkc sam -d label=y $EVER -d p_settings=write)" 400400

echo "12. the portal itself: settings, logs and reports"
PK=$(mk ann --data-urlencode "label=a program that looks after the portal" $EVER -d p_settings=write -d p_logs=read -d p_reports=write -d p_devices=read)
printf '%s\n' "$PK" >"$DIR/portal-key"
chmod 600 "$DIR/portal-key"
check "the help lists the commands of the portal itself" "$("$PB" api help | grep -cE '^  (list-settings|read-log|list-reports|change-setting|reset-settings|send-test-mail|create-report|report-action|delete-report) ')" 9
check "a setting is read with what it can be" "$(cli portal-key list-settings | js '[(s["value"], s["default"], s["changed"], s["least"], s["unit"]) for s in d if s["key"] == "log_days"]')" "[('30', '30', False, 1, 'days')]"
check "it is changed, and in force" "$(cli portal-key change-setting --key log_days --value 45 | js '(d["key"], d["value"], d["changed"])')" "('log_days', '45', True)"
cli portal-key change-setting --key log_days --value 0 >/dev/null 2>"$DIR/cli-err"
check "a value the page would refuse is refused in its words, and nothing changes" "$? $(grep -c 'nothing was changed' "$DIR/cli-err") $(cli portal-key list-settings | js '[s["value"] for s in d if s["key"] == "log_days"][0]')" "1 1 45"
cli portal-key change-setting --key no_such --value 1 >/dev/null 2>"$DIR/cli-err"
check "a key that is no setting ends with 1" "$? $(grep -c 'no setting called' "$DIR/cli-err")" "1 1"
check "every setting is put back" "$(cli portal-key reset-settings | js 'sum(s["changed"] for s in d)')" 0
cli portal-key send-test-mail >/dev/null 2>"$DIR/cli-err"
check "a test message that cannot be sent ends with 1 and says why" "$? $(test -s "$DIR/cli-err" && echo said)" "1 said"
check "the change is in the activity record, under the account's name" "$(api "$MK" '/activity?who=ann&limit=50' | js 'sum("Keep logs for" in e["what"] and "45" in e["what"] for e in d) >= 1')" True

check "the portal's log, as it holds it now" "$(cli portal-key read-log --level debug | js 'd["of"] + " " + d["day"] + " " + str(len(d["lines"]) > 0)')" "portal now True"
check "a limit gives the newest lines" "$(cli portal-key read-log --limit 3 | js 'len(d["lines"])')" 3
check "a day that has a log is read" "$(cli portal-key read-log --day "$(cli portal-key read-log | js 'd["days"][0]')" | js 'len(d["lines"]) > 0')" True
cli portal-key read-log --day 2001-01-01 >/dev/null 2>"$DIR/cli-err"
check "a day that has none ends with 1" "$? $(grep -c 'no log of that day' "$DIR/cli-err")" "1 1"
cli portal-key read-log --of nothing >/dev/null 2>"$DIR/cli-err"
check "a device that is not there ends with 1" "$?" 1

REPID=$(cli portal-key create-report --name "patches every Monday" --page /patches --every week --weekday 1 --hour 6 | js 'd["id"]')
check "a report is set up, for the account the key is of" "$(cli portal-key list-reports --all | js '[r["owner"] + " " + str(r["mine"]) + " " + r["every"] + " " + str(r["weekday"]) + " " + str(r["keep"]) for r in d if r["id"] == "'$REPID'"]')" "['ann True week 1 14']"
check "it is made now" "$(cli portal-key report-action --id "$REPID" --action now | js 'str(len(d["made"])) + " " + str(d["made"][0]["size"] > 0) + " " + str("problem" in d)')" "1 True False"
check "it is turned off" "$(cli portal-key report-action --id "$REPID" --action off | js 'd["off"]')" True
check "and on" "$(cli portal-key report-action --id "$REPID" --action on | js 'd["off"]')" False
cli portal-key create-report --name x --page /settings --every day --hour 6 >/dev/null 2>"$DIR/cli-err"
check "a page that has no spreadsheet is refused before anything is sent" "$?" 2
cli portal-key create-report --name x --page /vulnerabilities --every day --hour 6 >/dev/null 2>"$DIR/cli-err"
check "nobody has a report made of a page their key may not read" "$? $(grep -c 'vulnerabilities at the level read' "$DIR/cli-err")" "1 1"
OK12=$(mk pat --data-urlencode "label=an operator who reads reports" $EVER -d p_reports=write -d p_devices=read)
check "another account sees the report and may not touch it" "$(api "$OK12" /reports | js '[r["mine"] for r in d if r["id"] == "'$REPID'"]') $(apic "$OK12" /reports/$REPID/off -X POST) $(apic "$OK12" /reports/$REPID -X DELETE)" "[False] 404 404"
check "it is removed, with what it made" "$(cli portal-key delete-report --id "$REPID" | js 'd["did"]')" "removed, with everything it made"
check "and is gone" "$(cli portal-key list-reports --all | js 'sum(r["id"] == "'$REPID'" for r in d)')" 0

LK3=$(mk ann --data-urlencode "label=the portal for some devices only" -d ends=never -d where=chosen -d "device=$AID" -d p_settings=write -d p_logs=read -d p_reports=write -d p_devices=read)
check "a key for some devices only reaches none of it" "$(apic "$LK3" /settings)$(apic "$LK3" /logs)$(apic "$LK3" /reports)$(apic "$LK3" /settings/reset -X POST)" 403403403403
check "an operator has no key that reads the settings or the logs" "$(mkc sam -d label=x $EVER -d p_settings=read)$(mkc sam -d label=y $EVER -d p_logs=read)" 400400

echo "13. accounts, roles and sign-in providers"
AK=$(mk ann --data-urlencode "label=a program that manages people" $EVER -d p_accounts=write -d p_settings=write -d p_activity=read)
printf '%s\n' "$AK" >"$DIR/people-key"
chmod 600 "$DIR/people-key"
check "the help lists the commands for people" "$("$PB" api help | grep -cE '^  (list-accounts|list-roles|list-sign-in-providers|create-account|change-account|sign-out-everybody|set-account-password|delete-account|create-role|update-role|delete-role|create-sign-in-provider|update-sign-in-provider|delete-sign-in-provider) ')" 14
(umask 077; printf '%s\n' 'kim-password-12345' >"$DIR/kim.pw"; printf '%s\n' 'another-password-1' >"$DIR/kim2.pw")
check "an account is made, its password read from a file" "$(cli people-key create-account --name kim --role viewer --email kim@example.com --password-file "$DIR/kim.pw" | js 'd["name"] + " " + d["role"] + " " + d["email"] + " " + str(d["mine"])')" "kim viewer kim@example.com True"
check "it signs in with that password" "$(code -d name=kim -d token=kim-password-12345 $URL/login)" 303
check "no answer holds a password or what is made of one" "$(cli people-key list-accounts --all | grep -ciE 'password|hash|salt')" 0
cli people-key create-account --name lee --role viewer >/dev/null 2>"$DIR/cli-err"
check "an account is not made without a file for its password" "$?" 2
cli people-key create-account --name lee --role viewer --password-file "$DIR/none.pw" >/dev/null 2>"$DIR/cli-err"
check "a file that is not there ends with 1, and nothing is asked" "$? $(grep -c 'so nothing was asked' "$DIR/cli-err") $(cli people-key list-accounts --all | js 'sum(a["name"] == "lee" for a in d)')" "1 1 0"
check "its role is changed" "$(cli people-key change-account --name kim --change role --value operator | js 'd["role"]')" operator
check "it is turned off, and signs in no more" "$(cli people-key change-account --name kim --change disable | js 'd["off"]') $(code -d name=kim -d token=kim-password-12345 $URL/login)" "True 401"
check "and on again" "$(cli people-key change-account --name kim --change enable | js 'd["off"]')" False
check "its password is set from a file, and the old one is over" "$(cli people-key set-account-password --name kim --password-file "$DIR/kim2.pw" | js 'd["name"]') $(code -d name=kim -d token=another-password-1 $URL/login) $(code -d name=kim -d token=kim-password-12345 $URL/login)" "kim 303 401"
cli people-key change-account --name ann --change disable >/dev/null 2>"$DIR/cli-err"
cli people-key set-account-password --name ann --password-file "$DIR/kim2.pw" >/dev/null 2>"$DIR/cli-err"
check "nor sets its own account's password" "$? $(grep -c 'is changed on your account page' "$DIR/cli-err")" "1 1"
cli people-key change-account --name ann --change disable >/dev/null 2>"$DIR/cli-err"
check "a key does not take its own account's rights" "$? $(grep -c 'the account you are signed in with' "$DIR/cli-err")" "1 1"

check "a role is made" "$(cli people-key create-role --name auditor --about "reads everything" --grants devices=read,activity=read | js 'd["name"] + " " + d["grants"]["activity"] + " " + str(d["built_in"])')" "auditor read False"
check "and replaced whole" "$(cli people-key update-role --name auditor --grants devices=read,inventory=read | js 'd["grants"].get("inventory", "none") + " " + d["grants"].get("activity", "none")')" "read none"
cli people-key create-role --name bad --grants devices >/dev/null 2>"$DIR/cli-err"
check "a permission without a level is refused before anything is sent" "$?" 2
check "an account is given it" "$(cli people-key change-account --name kim --change role --value auditor | js 'd["role"]')" auditor
cli people-key delete-role --name auditor >/dev/null 2>"$DIR/cli-err"
check "a role an account has is not deleted with nothing said" "$? $(grep -c 'say which role' "$DIR/cli-err")" "1 1"
check "it is deleted, and its account given another" "$(cli people-key delete-role --name auditor --move-to viewer | js 'd["did"]') $(cli people-key list-accounts --all | js '[a["role"] for a in d if a["name"] == "kim"][0]')" "deleted viewer"

check "a sign-in provider is added" "$(cli people-key create-sign-in-provider --id corp --name Corp --kind saml --metadata https://idp.example.com/metadata | js 'd["id"] + " " + d["kind"]')" "corp saml"
check "and listed" "$(cli people-key list-sign-in-providers | js '[v["name"] for v in d]')" "['Corp']"
check "and changed" "$(cli people-key update-sign-in-provider --id corp --name "Corp SSO" --metadata https://idp.example.com/metadata --off | js 'd["name"] + " " + str(d["off"])')" "Corp SSO True"
check "and removed" "$(cli people-key delete-sign-in-provider --id corp | js 'd["did"][:7]')" removed
curl -s -o /dev/null -c "$DIR/kim.jar" -d name=kim -d token=another-password-1 $URL/login
check "an account is signed out everywhere" "$(code -b "$DIR/kim.jar" $URL/account) $(cli people-key change-account --name kim --change sign-out | js 'd["name"]') $(code -b "$DIR/kim.jar" $URL/account)" "200 kim 303"
check "the account is deleted" "$(cli people-key delete-account --name kim | js 'd["did"][:7]')" deleted
check "all of it is in the activity record, under the account's name" "$(api "$AK" '/activity?who=ann&limit=100' | js 'sum(("kim" in e["what"]) or ("auditor" in e["what"]) or ("Corp" in e["what"]) for e in d) >= 10')" True

LK4=$(mk ann --data-urlencode "label=people for some devices only" -d ends=never -d where=chosen -d "device=$AID" -d p_accounts=write -d p_settings=write)
check "a key for some devices only reaches none of it" "$(apic "$LK4" /accounts)$(apic "$LK4" /roles)$(apic "$LK4" /sign-in-providers)" 403403403
check "an operator has no key for accounts" "$(mkc sam -d label=x $EVER -d p_accounts=read)" 400

echo "14. the setup as a file"
SK=$(mk ann --data-urlencode "label=the setup, from a repository" $EVER -d p_settings=write -d p_accounts=write -d p_tags=write -d p_scripts=write -d p_script-editing=write \
	-d p_devices=read -d p_inventory=read -d p_jobs=write -d p_install=write -d p_restart=write)
printf '%s\n' "$SK" >"$DIR/setup-key"
chmod 600 "$DIR/setup-key"
cat >"$DIR/fleet.json" <<'EOF'
{
 "tags": [{"name": "setup:web"}, {"name": "setup:linux", "by_rule": true, "os": "linux"}],
 "scripts": [{"name": "setup: web answers", "shell": "sh", "body": "curl -fsS http://127.0.0.1/\n"}],
 "held": [{"pattern": "postgresql-*", "tag": "setup:web", "why": "the upgrade is planned for March"}],
 "jobs": [{"title": "setup: security fixes, nightly", "policy": true, "schedule": "0 3 * * *", "tags": ["setup:web"], "updates": "security",
           "after": [{"do": "script", "script": "setup: web answers"}], "restart": "if-required"}]
}
EOF
before=$(cli setup-key export-setup | sha256sum)
check "a dry run names every change" "$(cli setup-key apply-setup --setup "$DIR/fleet.json" --dry-run | js 'str(d["dry_run"]) + " " + " ".join(c["did"] + ":" + c["section"] for c in d["changes"])')" "True add:tags add:tags add:scripts add:held add:jobs"
check "and changes nothing" "$([ "$(cli setup-key export-setup | sha256sum)" = "$before" ] && echo same)" same
check "it is applied" "$(cli setup-key apply-setup --setup "$DIR/fleet.json" | js 'len(d["changes"])')" 5
check "a second time there is nothing to do" "$(cli setup-key apply-setup --setup "$DIR/fleet.json" | js 'len(d["changes"])')" 0
check "the job names its tag and its script" "$(cli setup-key export-setup | js '[(j["tags"], j["after"][0]["script"], j["schedule"]) for j in d["jobs"] if j["title"].startswith("setup:")]')" "[(['setup:web'], 'setup: web answers', '0 3 * * *')]"
check "what the portal writes is applied again without a change, from standard input too" "$(cli setup-key export-setup | cli setup-key apply-setup --setup - --prune | js 'len(d["changes"]) + len(d["not_in_file"])')" 0
sed -i 's/"0 3 \* \* \*"/"0 4 * * *"/' "$DIR/fleet.json"
JB=$(cli setup-key list-jobs --all | js '[j["id"] for j in d if j["title"].startswith("setup:")][0]')
check "a changed schedule is the one change" "$(cli setup-key apply-setup --setup "$DIR/fleet.json" | js '[(c["did"], c["section"], c["fields"]) for c in d["changes"]]')" "[('change', 'jobs', ['schedule'])]"
check "and the job is the same job" "$(cli setup-key list-jobs --all | js '[j["id"] for j in d if j["title"].startswith("setup:")][0]')" "$JB"
printf '{"tags": [{"name": "new"}], "held": [{"pattern": "x", "tag": "no-such"}, {"pattern": "y", "device": "nowhere"}]}\n' >"$DIR/wrong.json"
cli setup-key apply-setup --setup "$DIR/wrong.json" >/dev/null 2>"$DIR/cli-err"
check "a document that names what is not there changes nothing and says all of it" "$? $(grep -c 'nothing was changed.*no-such.*nowhere' "$DIR/cli-err") $(cli setup-key export-setup | js 'sum(t["name"] == "new" for t in d["tags"])')" "1 1 0"
printf '{"tag": []}\n' >"$DIR/wrong.json"
cli setup-key apply-setup --setup "$DIR/wrong.json" >/dev/null 2>"$DIR/cli-err"
check "a misspelled section is refused" "$? $(grep -c 'unknown field' "$DIR/cli-err")" "1 1"
printf 'tags:\n- name: x\n' >"$DIR/wrong.json"
cli setup-key apply-setup --setup "$DIR/wrong.json" >/dev/null 2>"$DIR/cli-err"
check "a file that holds no JSON is refused before anything is sent" "$?" 2
check "with prune what the file does not name goes, a job before its script" "$(cli setup-key export-setup | python3 -I -c '
import json, sys
d = json.load(sys.stdin)
for part, name in (("jobs", "title"), ("held", "tag"), ("scripts", "name"), ("tags", "name")):
    d[part] = [one for one in d[part] if not one.get(name, "").startswith("setup:")]
print(json.dumps({part: d[part] for part in ("jobs", "held", "scripts", "tags")}))' | cli setup-key apply-setup --setup - --prune | js '" ".join(c["did"] + ":" + c["section"] for c in d["changes"])')" "delete:jobs delete:held delete:scripts delete:tags delete:tags"
check "and the portal is as it was" "$([ "$(cli setup-key export-setup | sha256sum)" = "$before" ] && echo same)" same
check "a key for the settings alone is told what it does not see" "$(cli portal-key export-setup | js '"jobs" in d, "jobs" in d["left_out"], "log_days" in d["settings"]')" "False True True"
cli portal-key apply-setup --setup "$DIR/fleet.json" >/dev/null 2>"$DIR/cli-err"
check "and applies no section it may not change" "$? $(grep -c 'the document has the section' "$DIR/cli-err")" "1 1"

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
