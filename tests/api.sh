#!/bin/sh
# End-to-end test of the API for other programs.
#
#   sh tests/api.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, makes
# accounts and keys, and checks what a key may read and do, what it may not,
# and that nothing private comes back. Needs python3 to read the answers.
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

"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.out" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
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
key() { # name role -> a key of that account
	curl -s -b "$JAR" -d "csrf=$CSRF" -d "name=$1" -d "role=$2" -d "password=$1-password-12345" -o /dev/null $URL/accounts
	code -c "$DIR/$1" -d "name=$1" -d "token=$1-password-12345" $URL/login >/dev/null
	c=$(curl -s -b "$DIR/$1" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
	curl -s -b "$DIR/$1" -d "csrf=$c" --data-urlencode "label=the $2's script" $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1
}
VK=$(key vera viewer)
OK=$(key omar operator)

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

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
