#!/bin/sh
# End-to-end test of the API for other programs.
#
#   sh tests/api.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, makes
# accounts and keys, and checks what a key may read and do, what it may not,
# what a key made for less is held to, and that nothing private comes back. Needs python3 to read the answers.
# Installs nothing.
set -u
PB=${1:?usage: api.sh /path/to/patchbreech}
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
finish() {
	kill "$PID" 2>/dev/null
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
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*--enrol \([0-9a-f]*\).*/\1/p' | head -1)
A=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"web-01\"}" $URL/api/v1/enrol | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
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
account vera viewer
account omar operator
VK=$(mk vera --data-urlencode "label=the viewer's script" -d where=all)
OK=$(mk omar --data-urlencode "label=the operator's script" -d where=all -d may=check -d may=install -d may=restart -d may=jobs)

echo "1. keys"
check "a key is made and shown once" "$(echo "$VK" | grep -c '^pb_[0-9a-f]\{12\}_[0-9a-f]\{48\}$')" 1
check "the account page lists it, without the key itself" "$(curl -s -b "$DIR/vera" $URL/account | grep -c "the viewer&#39;s script")$(curl -s -b "$DIR/vera" $URL/account | grep -c "$VK")" 10
check "only its hash is kept on disk" "$(grep -c "${VK##*_}" "$DIR/data/accounts.json")" 0
check "a key with no label is refused" "$(code -b "$DIR/vera" -d "csrf=$(curl -s -b "$DIR/vera" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)" -d label= $URL/account/keys)" 400
check "the administrator token has no keys" "$(code -b "$JAR" -d "csrf=$CSRF" -d label=x $URL/account/keys)" 400

echo "2. who gets in"
check "no key is refused, as JSON" "$(curl -s $URL/api/v2/devices | js 'd["error"][:15]')" "send an API key"
check "with the status for it" "$(code $URL/api/v2/devices)" 401
check "a made-up key is refused" "$(apic pb_000000000000_00 /devices)" 401
check "a device's own secret is not a key" "$(apic "$A" /devices)" 401
check "a session cookie is not a key" "$(code -b "$JAR" $URL/api/v2/devices)" 401
check "a real key gets in" "$(apic "$VK" /devices)" 200
check "the API says who you are and what there is" "$(api "$VK" '' | js 'd["you"] + " " + str(len(d["read"]) > 5)')" "vera True"
check "a part that does not exist says so as JSON" "$(api "$VK" /nonsense | js 'd["error"][:21]')" "there is no such part"

echo "3. reading"
check "the devices" "$(api "$VK" /devices | js 'str(len(d)) + " " + d[0]["name"] + " " + str(d[0]["pending"]) + " " + str(d[0]["security_pending"]) + " " + str(d[0]["blocked"])')" "1 web-01 2 2 1"
check "one device, with its updates and what installing each takes" "$(api "$VK" /devices/$AID | js '" ".join(u["name"] + ":" + u.get("installing_takes", "-") for u in d["updates"])')" "curl:routine linux-image-generic:restart held-back:-"
check "and its hardware" "$(api "$VK" /devices/$AID | js 'd["asset"]["serial"]')" ABC1234
check "nothing about a device's secret comes back" "$(api "$VK" /devices/$AID | grep -ci "secret\|$ASECRET\|hash")" 0
check "a device that does not exist is not found" "$(apic "$VK" /devices/ffffffffffff)" 404
check "its software" "$(api "$VK" /devices/$AID/software | js 'len(d)')" 2
check "software by name across devices" "$(api "$VK" '/software?name=openssl' | js 'd[0]["device"] + " " + d[0]["version"]')" "web-01 3.0.13"
check "software with no name asked for is refused with a reason" "$(apic "$VK" /software)" 400
check "the patches, security fixes first" "$(api "$VK" /patches | js 'str(len(d)) + " " + d[0]["devices"][0]["name"] + " " + d[1]["installing_takes"]')" "2 web-01 restart"
check "the overview" "$(api "$VK" /overview | js 'str(d["devices"]) + " " + str(d["updates_pending"]) + " " + str(d["pending_by_what_installing_takes"]["routine"])')" "1 2 1"
check "the tags" "$(api "$VK" /tags | js 'str(any(t["name"] == "linux" and "web-01" in t["devices"] for t in d))')" True
check "the activity record" "$(api "$VK" '/activity?limit=3' | js 'len(d)')" 3
check "no jobs yet" "$(api "$VK" /jobs | js 'len(d)')" 0

echo "4. doing"
check "a viewer's key may not send work" "$(apic "$VK" /devices/$AID/check -X POST)" 403
check "and is told why" "$(api "$VK" /devices/$AID/check -X POST | js 'd["error"]')" "this key's account has the role viewer, and this needs the role operator"
J=$(api "$OK" /devices/$AID/check -X POST | js 'd["job"]')
check "an operator's key starts a check" "$(echo "$J" | grep -c '^[0-9a-f]\{12\}$')" 1
check "the job can be read back" "$(api "$VK" /jobs/$J | js 'd["title"] + " " + str(len(d["runs"]))')" "Check web-01 for updates 1"
check "the record names the person whose key it was" "$(api "$VK" /activity | js 'str(any(e["who"] == "omar" and "Check web-01" in e["what"] for e in d))')" True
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
KID=$(echo "$VK" | cut -d_ -f2)
c=$(curl -s -b "$DIR/vera" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "a key is revoked" "$(code -b "$DIR/vera" -d "csrf=$c" $URL/account/keys/$KID/revoke)" 303
check "and no longer gets in" "$(apic "$VK" /devices)" 401
check "an account that is turned off takes its keys with it" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/accounts/omar/disable)$(apic "$OK" /devices)" 303401

echo "6. a key made for less"
LOG=$DIR/data/logs/portal-$(date +%F).log
# A second device, and a tag of its own for each.
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*--enrol \([0-9a-f]*\).*/\1/p' | head -1)
B=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"db-01\"}" $URL/api/v1/enrol | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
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
RK=$(mk sam -d 'label=reads' -d where=all)
IK=$(mk sam -d 'label=installs' -d where=all -d may=install)
WK=$(mk sam -d 'label=web only' -d where=tags -d tag=web -d may=check -d may=jobs)
EK=$(mk sam -d 'label=short lived' -d where=all -d may=install -d "until=$(date +%F)")
FK=$(mk sam -d 'label=everything' -d where=all -d may=check -d may=install -d may=restart -d may=jobs)
check "five keys are made" "$(printf '%s\n' "$RK" "$IK" "$WK" "$EK" "$FK" | grep -c '^pb_[0-9a-f]\{12\}_[0-9a-f]\{48\}$')" 5

echo "6a. making one"
check "a key that does not say where is refused" "$(mkc sam -d label=x)" 400
check "one for tags with none chosen is refused" "$(mkc sam -d label=x -d where=tags)" 400
check "one for every device and for tags at once is refused" "$(mkc sam -d label=x -d where=all -d tag=web)" 400
check "one for a tag that does not exist is refused" "$(mkc sam -d label=x -d where=tags -d tag=nope)" 400
check "one for something a key cannot do is refused" "$(mkc sam -d label=x -d where=all -d may=delete)" 400
check "one whose last day has passed is refused" "$(mkc sam -d label=x -d where=all -d until=2020-01-01)" 400
check "a viewer cannot make a key that does things" "$(mkc vic -d label=x -d where=all -d may=check)" 400
check "nothing was made by any of those" "$(curl -s -b "$DIR/sam" $URL/account | grep -c 'keys/[0-9a-f]*/revoke')$(curl -s -b "$DIR/vic" $URL/account | grep -c 'keys/[0-9a-f]*/revoke')" 50
PAGE=$(curl -s -b "$DIR/sam" $URL/account)
check "the page says what each key may do" "$(echo "$PAGE" | grep -c 'data-label="May">read only<')$(echo "$PAGE" | grep -c 'data-label="May">read; install updates<')$(echo "$PAGE" | grep -c 'data-label="May">read; check devices for updates; make, change and run jobs and policies<')" 121
check "where" "$(echo "$PAGE" | grep -c 'data-label="Where">every device<')$(echo "$PAGE" | grep -c 'data-label="Where">devices tagged web<')" 41
check "and until when" "$(echo "$PAGE" | grep -c 'data-label="Until">no end<')$(echo "$PAGE" | grep -c "data-label=\"Until\">$(date +%F)<")" 41
check "none has ended, and none is from before scopes" "$(echo "$PAGE" | grep -c 'label danger">ended\|made before keys had a scope')" 0
FORM=$(echo "$PAGE" | sed -n '/action="\/account\/keys"/,/<\/form>/p')
check "the form is plain fields, with no script in it" "$(echo "$FORM" | grep -c 'name="where"')$(echo "$FORM" | grep -c 'name="may"')$(echo "$FORM" | grep -c 'name="until" type="date"')$(echo "$FORM" | grep -o 'name="tag" value="web"' | wc -l)$(echo "$FORM" | grep -ci '<script\|onclick\|onchange')" 25110
check "the record says a key's scope" "$(api "$FK" /activity | js 'str(any(e["who"] == "sam" and e["what"] == "Made an API key for \"web only\": it may read; check devices for updates; make, change and run jobs and policies, on devices tagged web, until no end" for e in d))')" True
check "and its last day" "$(api "$FK" /activity | js 'str(any(e["what"] == "Made an API key for \"short lived\": it may read; install updates, on every device, until '"$(date +%F)"'" for e in d))')" True
check "the API tells a key what it is" "$(api "$WK" '' | js '",".join(d["key"]["may"]) + " " + ",".join(d["key"]["only_devices_tagged"]) + " " + str(d["key"]["until"])')" "read,check,jobs web None"

echo "6b. what a key may do"
check "a key made to read reads" "$(apic "$RK" /devices)$(apic "$RK" /jobs)$(apic "$RK" /activity)" 200200200
check "it may not check" "$(apic "$RK" /devices/$AID/check -X POST) $(api "$RK" /devices/$AID/check -X POST | js 'd["error"]')" "403 this key may not check devices for updates"
check "nor install" "$(apic "$RK" /devices/$AID/install -d '{"updates":"all"}') $(api "$RK" /devices/$AID/install -d '{"updates":"all"}' | js 'd["error"]')" "403 this key may not install updates"
check "nor restart" "$(apic "$RK" /devices/$AID/restart -X POST) $(api "$RK" /devices/$AID/restart -X POST | js 'd["error"]')" "403 this key may not restart devices"
check "nor make a job" "$(apic "$RK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"]}") $(api "$RK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"]}" | js 'd["error"]')" "403 this key may not make, change and run jobs and policies"
check "nor run one" "$(apic "$RK" /jobs/$P/run -X POST)" 403
check "nor turn one off" "$(apic "$RK" /jobs/$P/disable -X POST)" 403
check "a key made to install installs" "$(apic "$IK" /devices/$AID/install -d '{"updates":"security","only":"routine"}')" 201
check "but not with a restart after" "$(apic "$IK" /devices/$AID/install -d '{"updates":"all","restart":"if-required"}') $(api "$IK" /devices/$AID/install -d '{"updates":"all","restart":"always"}' | js 'd["error"]')" "403 this key may not restart devices"
check "and does not check, restart or make jobs" "$(apic "$IK" /devices/$AID/check -X POST)$(apic "$IK" /devices/$AID/restart -X POST)$(apic "$IK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"],\"updates\":\"all\"}")" 403403403
check "a refusal is in the log with the key's label and owner, one line for each of the three" "$(grep -c 'path=/api/v2/devices/.* status=403 .*note="key installs of sam, refused: this key may not restart devices"' "$LOG")" 3
check "one line for each" "$(grep -c 'note="key reads of sam, refused: this key may not install updates"' "$LOG")" 2
check "and never the key" "$(grep -c "${IK##*_}\|${RK##*_}" "$LOG")" 0
ALL=$(api "$FK" /jobs -d '{"title":"All of linux","tags":["linux"],"updates":"security","when":"recurring","schedule":"0 3 * * *","restart":"if-required"}' | js 'd["job"]')
DBJ=$(api "$FK" /devices/$BID/check -X POST | js 'd["job"]')
check "a key made for everything does everything" "$(echo "$ALL$DBJ" | grep -c '^[0-9a-f]\{24\}$')" 1
JK=$(mk sam -d 'label=jobs alone' -d where=all -d may=jobs)
check "a key for jobs alone may not make one that installs" "$(apic "$JK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"],\"updates\":\"all\"}") $(api "$JK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$AID\"],\"updates\":\"all\"}" | js 'd["error"]')" "403 this key may not install updates"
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
check "a key for jobs alone may not run it, and is told why" "$(apic "$JK" /jobs/$SJ/run -X POST) $(api "$JK" /jobs/$SJ/run -X POST | js 'd["error"]')" "403 this key may not run saved scripts on devices"
NK=$(mk sam -d 'label=all but scripts' -d where=all -d may=check -d may=install -d may=restart -d may=jobs)
check "nor may a key allowed everything but scripts" "$(apic "$NK" /jobs/$SJ/run -X POST)" 403
SK=$(mk sam -d 'label=jobs and scripts' -d where=all -d may=jobs -d may=scripts)
check "a key allowed scripts may" "$(apic "$SK" /jobs/$SJ/run -X POST)" 200
check "the form offers scripts as its own thing" "$(curl -s -b "$DIR/sam" $URL/account | grep -c 'name="may" value="scripts"')" 1

echo "6c. a key for some devices only"
check "the devices are its own" "$(api "$WK" /devices | js '",".join(x["name"] for x in d)')" web-01
check "and all of them for a key for every device" "$(api "$RK" /devices | js '",".join(x["name"] for x in d)')" db-01,web-01
check "its own device is there" "$(apic "$WK" /devices/$AID)$(apic "$WK" /devices/$AID/software)" 200200
check "another does not exist" "$(apic "$WK" /devices/$BID) $(api "$WK" /devices/$BID | js 'd["error"]')" "404 there is nothing with that ID"
check "exactly as one that really does not" "$(api "$WK" /devices/$BID)" "$(api "$WK" /devices/ffffffffffff)"
check "nor its software" "$(apic "$WK" /devices/$BID/software)" 404
check "software by name is on its devices only" "$(api "$WK" '/software?name=openssl' | js '",".join(x["device"] + ":" + x["version"] for x in d)')" web-01:3.0.13
check "and on both for a key for every device" "$(api "$RK" '/software?name=openssl' | js 'len(d)')" 2
check "the patches are its devices' only" "$(api "$WK" /patches | js '",".join(sorted(x["name"] for x in d)) + " " + ",".join(sorted({n["name"] for x in d for n in x["devices"]}))')" "curl,linux-image-generic web-01"
check "and three for a key for every device" "$(api "$RK" /patches | js 'len(d)')" 3
check "the vulnerabilities are its devices' only" "$(api "$WK" /vulnerabilities | grep -c 'CVE-2026-0001\|db-01')" 0
check "and the other device's too for a key for every device" "$(api "$RK" /vulnerabilities | js '",".join(x["id"] + ":" + x["devices"][0]["name"] for x in d if x["id"] == "CVE-2026-0001")')" CVE-2026-0001:db-01
check "the overview counts its devices only" "$(api "$WK" /overview | js 'str(d["devices"]) + " " + str(d["updates_pending"]) + " " + str(d["with_security_fixes_pending"])')" "1 2 1"
check "and both for a key for every device" "$(api "$RK" /overview | js 'str(d["devices"]) + " " + str(d["updates_pending"])')" "2 3"
check "the tags are the ones its devices carry, with its devices" "$(api "$WK" /tags | js 'str("web" in [t["name"] for t in d]) + " " + str("db" in [t["name"] for t in d]) + " " + ",".join(sorted({n for t in d for n in t["devices"]}))')" "True False web-01"
check "the activity record is not for it, and it is told why" "$(apic "$WK" /activity) $(api "$WK" /activity | js 'd["error"]')" "403 this key is for devices tagged web only, and the activity record is about every device"
check "the jobs are those on its devices alone" "$(api "$WK" /jobs | js 'str(len(d) > 0) + " " + str(any(j["title"] in ("All of linux", "Check db-01 for updates") for j in d))')" "True False"
check "a key for every device has the others too" "$(api "$RK" /jobs | js 'str(sum(j["title"] in ("All of linux", "Check db-01 for updates") for j in d))')" 2
check "the policies too" "$(api "$WK" /policies | js '",".join(j["title"] for j in d)')" Nightly
check "a job on another device does not exist" "$(apic "$WK" /jobs/$DBJ)$(apic "$WK" /jobs/$ALL)" 404404
check "nor to run, turn off or skip" "$(apic "$WK" /jobs/$ALL/run -X POST)$(apic "$WK" /jobs/$ALL/disable -X POST)$(apic "$WK" /jobs/$DBJ/run -X POST)$(apic "$WK" /jobs/$ALL/skip -X POST)" 404404404404
check "which changed nothing" "$(api "$FK" /jobs/$ALL | js 'str(d["enabled"]) + " " + str(d["times_run"])')" "True 0"
check "a job's runs name no other device" "$(api "$WK" /jobs/$J | js '",".join(sorted({x["device"] for x in d["runs"]}))')" web-01
check "it may not act on another device" "$(apic "$WK" /devices/$BID/check -X POST)" 404
WJ=$(api "$WK" /devices/$AID/check -X POST | js 'd["job"]')
check "and may on its own" "$(echo "$WJ" | grep -c '^[0-9a-f]\{12\}$')" 1
check "a job it makes is held to its devices for good" "$(api "$FK" /jobs/$WJ | js 'd["on"]')" "web-01, and only those tagged web"
check "a job naming another device finds no such device" "$(apic "$WK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$BID\"]}") $(api "$WK" /jobs -d "{\"title\":\"x\",\"devices\":[\"$BID\"]}" | js 'd["error"][:30]')" "400 there is no device with the ID"
check "a job on a tag that reaches another device is refused" "$(apic "$WK" /jobs -d '{"title":"x","tags":["linux"],"refresh":true}') $(api "$WK" /jobs -d '{"title":"x","tags":["linux"],"refresh":true}' | js 'd["error"]')" "403 this key is for devices tagged web only, and this job would reach others"
check "and one that installs, which it may not" "$(apic "$WK" /jobs -d '{"title":"x","tags":["web"],"updates":"all"}')" 403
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
code -b "$JAR" -d "csrf=$CSRF" -d tag=web $URL/devices/$AID/tags >/dev/null
check "and back with the tag" "$(api "$WK" /devices | js 'len(d)')" 1

echo "6d. the owner's role"
check "the owner is made a viewer" "$(code -b "$JAR" -d "csrf=$CSRF" -d role=viewer $URL/accounts/sam/role)" 303
check "the key reads only from then on, and says why" "$(apic "$IK" /devices)$(apic "$IK" /devices/$AID/install -d '{"updates":"all"}') $(api "$IK" /devices/$AID/install -d '{"updates":"all"}' | js 'd["error"]')" "200403 this key's account has the role viewer, and this needs the role operator"
check "every key of theirs" "$(apic "$FK" /devices/$AID/check -X POST)$(apic "$FK" /jobs/$ALL/run -X POST)$(apic "$WK" /devices/$AID/check -X POST)" 403403403
check "the API tells the key so" "$(api "$FK" '' | js '",".join(d["key"]["may"])')" read
check "the owner is an operator again" "$(code -b "$JAR" -d "csrf=$CSRF" -d role=operator $URL/accounts/sam/role)" 303
check "and the key does again what it was made for, and no more" "$(apic "$IK" /devices/$AID/install -d '{"updates":"all"}')$(apic "$IK" /devices/$AID/check -X POST)" 201403

echo "6e. a key that has ended, and one from before scopes"
check "a key works on its last day" "$(apic "$EK" /devices)" 200
# The portal is stopped and its file changed: one key's last day becomes
# yesterday, and one is left as keys were kept before they had a scope.
kill "$PID"
wait "$PID" 2>/dev/null
YESTERDAY=$(python3 -I -c 'import datetime; print(datetime.date.today() - datetime.timedelta(days=1))')
python3 -I - "$DIR/data/accounts.json" "$YESTERDAY" <<'EOF'
import json, sys
path, yesterday = sys.argv[1], sys.argv[2]
accounts = json.load(open(path))
for key in accounts["sam"]["keys"]:
    if key["label"] == "short lived":
        key["until"] = yesterday
    if key["label"] == "everything":
        for field in ("scoped", "may", "tags", "until"):
            key.pop(field, None)
json.dump(accounts, open(path, "w"))
EOF
boot
check "a key past its last day is refused, and says when it ended" "$(apic "$EK" /devices) $(api "$EK" /devices | js 'd["error"]')" "403 this key ended on $YESTERDAY"
check "for everything" "$(apic "$EK" '')$(apic "$EK" /devices/$AID/install -d '{"updates":"all"}')$(apic "$EK" /jobs)" 403403403
check "which is in the log with its label and owner" "$(grep -c "note=\"key short lived of sam, refused: this key ended on $YESTERDAY\"" "$LOG")" 5
check "and never the key" "$(grep -c "${EK##*_}" "$LOG")" 0
PAGE=$(curl -s -b "$DIR/sam" $URL/account)
check "the page marks it as ended" "$(echo "$PAGE" | grep -c 'short lived <span class="label danger">ended</span>')" 1
check "and only it" "$(echo "$PAGE" | grep -c 'label danger">ended')" 1
check "a key from before scopes still works: reading" "$(api "$FK" /devices | js 'len(d)')$(apic "$FK" /activity)" 2200
check "and doing all its owner may" "$(apic "$FK" /devices/$BID/check -X POST)$(apic "$FK" /devices/$AID/install -d '{"updates":"all","restart":"if-required"}')$(apic "$FK" /jobs/$ALL/disable -X POST)" 201201200
check "the page says what it is" "$(echo "$PAGE" | grep -c 'data-label="May">everything you may do <span class="meta">(made before keys had a scope)</span>')" 1
check "the keys made with a scope are kept as they were" "$(apic "$RK" /devices/$AID/check -X POST)$(api "$WK" /devices | js 'len(d)')" 4031

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
