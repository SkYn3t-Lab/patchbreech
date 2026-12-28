#!/bin/sh
# End-to-end test of the portal and the agent on one machine.
#
#   sh tests/portal.sh /path/to/patchbreech [keep]
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), joins
# this machine with a real agent scan, adds two made-up devices, and checks
# that everything that should be refused is refused. With "keep" the portal
# is left running and its address and data directory are printed, for
# looking at the pages; otherwise everything is removed.
set -u
PB=${1:?usage: portal.sh /path/to/patchbreech [keep]}
. "$(dirname "$0")/database.sh"
pb_database
KEEP=${2:-}
PORT=${PORTAL_TEST_PORT:-18480}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
finish() {
	if [ "$KEEP" = keep ] && [ "$fails" -eq 0 ]; then
		echo "portal left running: $URL  pid $PID  data $DIR"
		echo "administrator token file: $DIR/data/admin-token"
		echo "its database is kept too; remove it with: $PB portal test-database drop $(echo "${PATCHBREECH_DATABASE##*/}" | cut -d'?' -f1)"
		pb_databases=""
	else
		kill "$PID" 2>/dev/null
		[ -z "${PID2:-}" ] || kill "$PID2" 2>/dev/null
		wait "$PID" 2>/dev/null
		pb_databases_drop
		rm -rf "$DIR"
	fi
}

"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done

echo "1. first start"
check "sign-in page is served" "$(code $URL/login)" 200
check "administrator token file is private" "$(stat -c %a "$DIR/data/admin-token")" 600
check "nothing but the token and the logs is kept as files" "$(ls "$DIR/data" | tr '\n' ' ')" "admin-token logs "
pb_stored "$DIR/stored"
check "what the portal keeps is in its database" "$(grep -c '^{"portal":{"admin_hash":"[0-9a-f]\{64\}"' "$DIR/stored")" 1
check "a backup of it is private" "$(stat -c %a "$DIR/stored")" 600
check "the token is not kept, only its hash" "$(grep -c "$(cat "$DIR/data/admin-token")" "$DIR/stored")" 0
check "pages need a session" "$(code $URL/)" 303
check "a strict content policy is sent" "$(curl -s -D - -o /dev/null $URL/login | grep -c "default-src 'self'")" 1

echo "2. signing in"
check "a wrong token is refused" "$(code -d token=wrong $URL/login)" 401
check "the right token signs in" "$(code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 303
check "the device list opens" "$(code -b "$JAR" $URL/)" 200
check "a form without its token is refused" "$(code -b "$JAR" -X POST $URL/add)" 403
CSRF=$(curl -s -b "$JAR" $URL/add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)

mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }

echo "3. this machine joins with a real scan"
T=$(mint)
check "an enrollment token was made" "${#T}" 32
check "the page gives the command that installs the agent and reads the token from standard input" "$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | grep -c '>echo [0-9a-f]* | patchbreech install agent --portal .* --enroll-file -<')" 1

# A place the identity cannot be kept in: a folder nothing may be written
# to. The administrator of a machine may write anywhere, so this is not
# tried as one.
if [ "$(id -u)" != 0 ]; then
	mkdir "$DIR/closed" && chmod 500 "$DIR/closed"
	out=$(echo "$T" | "$PB" agent --portal $URL --enroll-file - --state "$DIR/closed/agent.json" --once 2>&1)
	check "an agent that could not keep its identity does not enroll, and says its token was not used" "$(echo "$out" | grep -c 'This device was not enrolled, and its token was not used') $(echo "$out" | grep -c 'Enrolled')" "1 0"
	chmod 700 "$DIR/closed"
else
	echo "  not run  an identity that cannot be kept: this user may write anywhere"
fi
out=$(echo "$T" | "$PB" agent --portal $URL --enroll-file - --state "$DIR/agent.json" --once 2>&1)
check "the agent enrolled with that same token on standard input, and reported" "$(echo "$out" | grep -c 'Reported')" 1
check "and was not warned about how it was given" "$(echo "$out" | grep -c 'A secret was given')" 0
check "the token is nowhere in what the agent wrote" "$(echo "$out" | grep -c "$T")" 0
check "the agent's identity file is private" "$(stat -c %a "$DIR/agent.json")" 600
# The two other ways, with tokens the portal refuses, so that neither adds
# a device to what is counted below: each is read, and tried.
G=0123456789abcdef0123456789abcdef
printf '%s\n' "$G" >"$DIR/enroll-token"
out=$("$PB" agent --portal $URL --enroll-file "$DIR/enroll-token" --state "$DIR/from-file.json" --once 2>&1)
check "a token in a file is read and tried, with no warning" "$(echo "$out" | grep -c 'Enrollment failed') $(echo "$out" | grep -c 'A secret was given')" "1 0"
out=$(PATCHBREECH_ENROLL_TOKEN=$G "$PB" agent --portal $URL --state "$DIR/given.json" --once 2>&1)
check "one in the environment is tried too, and the agent says how to give it instead" "$(echo "$out" | grep -c 'Enrollment failed') $(echo "$out" | grep -c 'A secret was given in the environment.*secret="the enrollment token" with=--enroll-file')" "1 1"
check "and the token is not in what it wrote" "$(echo "$out" | grep -c "$G")" 0
out=$("$PB" agent --portal $URL --enroll "$G" --state "$DIR/typed.json" --once 2>&1)
check "one typed into the command is refused and not tried, and the agent says where to put it" "$(echo "$out" | grep -c 'Enrollment failed') $(echo "$out" | grep -c 'the enrollment token was typed into the command with --enroll.*name the file with --enroll-file') $([ -e "$DIR/typed.json" ] && echo made)" "0 1 "
check "and that token is not in what it wrote either" "$(echo "$out" | grep -c "$G")" 0
out=$(PATCHBREECH_ENROLL_TOKEN=$G "$PB" agent --portal $URL --enroll-file "$DIR/enroll-token" --state "$DIR/twice.json" --once 2>&1)
check "a token given both ways is refused" "$(echo "$out" | grep -c 'given twice') $([ -e "$DIR/twice.json" ] && echo made)" "1 "
out=$("$PB" agent --portal $URL --enroll-file "$DIR/no-such-file" --state "$DIR/nofile.json" --once 2>&1)
check "a file that is not there is said to be so" "$(echo "$out" | grep -c 'the file that holds the enrollment token cannot be read')" 1
out=$("$PB" agent --portal $URL --enroll-file - --state "$DIR/nothing.json" --once </dev/null 2>&1)
check "nothing on standard input is said to be so" "$(echo "$out" | grep -c 'was to come on standard input, and nothing came')" 1
check "the portal, given its database's address in the environment by these tests, says how to give it instead" "$(grep -c "A secret was given in the environment.*with=--database-file" "$DIR/portal.log")" 1
check "the device is listed" "$(curl -s -b "$JAR" $URL/ | grep -c ">$(hostname)</a>")" 1
check "the same token cannot be used twice" "$(code -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"again\"}" $URL/api/v1/enroll)" 401
out=$("$PB" agent --state "$DIR/agent.json" --once 2>&1)
check "it reports again with no token" "$(echo "$out" | grep -c 'Reported')" 1
out=$(echo x | "$PB" agent --portal http://192.0.2.1:9 --enroll-file - --state "$DIR/none.json" --once 2>&1)
check "plain http to another machine is refused" "$(echo "$out" | grep -c 'must use https')" 1

join() { # hostname -> "id.secret"
	curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enroll |
		sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'
}
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }

# Their updates carry names no repository holds: this machine, scanned for
# real in step 3, has updates of its own waiting, and a made-up one by the
# name of a real package would be counted together with it.
echo "4. two made-up devices"
A=$(join web-01)
B=$(join attic-nas)
check "a report is accepted" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.3.0","interval":3600,"reboot_required":true,"providers":["container","apt"],"updates":[{"provider":"apt","name":"acme-tls","current":"3.0.13-0ubuntu3.5","target":"3.0.13-0ubuntu3.6","security":true},{"provider":"apt","name":"acme-fetch","current":"8.5.0-2ubuntu10.6","target":"8.5.0-2ubuntu10.7","security":true},{"provider":"container","name":"proxy","current":"nginx:alpine (5e1bcd7a9c10)","target":"a3f9c21d04be"},{"provider":"container","name":"paste","current":"paste/app:stable (e3547da54e43)","blocked":"pinned by digest; the pin has to be moved by hand"},{"provider":"apt","name":"linux-image-generic","current":"6.8.0-48.48","target":"6.8.0-50.51","blocked":"kept back: installing it would add or remove other packages"}]}')" 200
check "a second device reports" "$(report "$B" '{"hostname":"attic-nas","os":"linux","arch":"arm64","agent":"0.3.0","interval":1,"providers":["apt"],"updates":[]}')" 200
check "a wrong secret is refused" "$(report "${A%.*}.0000" '{}')" 401
check "an unknown device is refused" "$(report "ffffffffffff.00" '{}')" 401
page=$(curl -s -b "$JAR" $URL/)
check "the list shows both" "$(echo "$page" | grep -c -E '>(web-01|attic-nas)</a>')" 2
check "a patch can be ticked on the Patches page" "$(curl -s -b "$JAR" $URL/patches | grep -c 'form="patchjob" type="checkbox" name="item" value="apt|acme-tls"')" 1
check "security fixes can be ticked in one go" "$(curl -s -b "$JAR" "$URL/patches?tick=security" | grep -c 'value="apt|acme-tls" aria-label="Choose acme-tls" checked')" 1
check "a job from the Patches page needs something ticked" "$(code -b "$JAR" -d "csrf=$CSRF" -d do=now $URL/patches/job)" 400
PJ=$(curl -s -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" -d do=now -d 'item=apt|acme-tls' -d 'item=apt|acme-fetch' $URL/patches/job | tr -d '\r' | sed -n 's/^Location: //p')
check "ticked patches start a job at once" "$(curl -s -b "$JAR" "$URL$PJ" | grep -c '<h1>Install 2 chosen updates on 1 device</h1>')" 1
check "aimed at the device that needs them" "$(curl -s -b "$JAR" "$URL$PJ" | grep -c '<strong>web-01</strong>')" 1
PLAN=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d do=plan -d 'item=apt|acme-tls' $URL/patches/job)
check "or open the job form with the chosen update filled in" "$(echo "$PLAN" | grep -c 'name="mode" value="manual" checked.*name="item" value="apt|acme-tls"')" 1
check "and the device that needs it ticked" "$(echo "$PLAN" | grep -c 'name="device" value="'"${A%.*}"'" checked')" 1
check "what is pending can be downloaded as a spreadsheet" "$(curl -s -b "$JAR" $URL/patches.csv | grep -c '^web-01,linux amd64,.*,apt,acme-tls,3.0.13-0ubuntu3.5,3.0.13-0ubuntu3.6,yes,,routine,')" 1
check "the download needs a session" "$(code $URL/patches.csv)" 303
check "the overview counts the devices" "$(curl -s -b "$JAR" $URL/dashboard | grep -c '<strong>3</strong><span>devices</span>')" 1
check "and breaks the pending updates down by kind" "$(curl -s -b "$JAR" $URL/dashboard | grep -c '<td class="name">apt</td><td data-label="Updates">')" 1
check "security fixes are counted" "$(curl -s -b "$JAR" $URL/devices/${A%.*} | grep -c '3 updates pending, 2 of them security fixes. 2 items cannot be updated automatically. A restart is needed')" 1
check "page text is escaped" "$(report "$A" '{"hostname":"<script>x</script>","os":"linux","arch":"amd64","providers":[],"updates":[]}')$(curl -s -b "$JAR" $URL/ | grep -c '<script>x')" 2000
report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.3.0","interval":3600,"reboot_required":true,"providers":["container","apt"],"updates":[{"provider":"apt","name":"acme-tls","current":"3.0.13-0ubuntu3.5","target":"3.0.13-0ubuntu3.6","security":true},{"provider":"apt","name":"acme-fetch","current":"8.5.0-2ubuntu10.6","target":"8.5.0-2ubuntu10.7","security":true},{"provider":"container","name":"proxy","current":"nginx:alpine (5e1bcd7a9c10)","target":"a3f9c21d04be"},{"provider":"container","name":"paste","current":"paste/app:stable (e3547da54e43)","blocked":"pinned by digest; the pin has to be moved by hand"},{"provider":"apt","name":"linux-image-generic","current":"6.8.0-48.48","target":"6.8.0-50.51","blocked":"kept back: installing it would add or remove other packages"}]}' >/dev/null

echo "5. ending a device's access"
check "ending access needs the form token" "$(code -b "$JAR" -X POST $URL/devices/${B%.*}/revoke)" 403
check "access is ended" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/devices/${B%.*}/revoke)" 303
check "its reports are now refused" "$(report "$B" '{}')" 401
check "the other device still reports" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.3.0","interval":3600,"reboot_required":true,"providers":["container","apt"],"updates":[{"provider":"apt","name":"acme-tls","current":"3.0.13-0ubuntu3.5","target":"3.0.13-0ubuntu3.6","security":true},{"provider":"apt","name":"acme-fetch","current":"8.5.0-2ubuntu10.6","target":"8.5.0-2ubuntu10.7","security":true},{"provider":"container","name":"proxy","current":"nginx:alpine (5e1bcd7a9c10)","target":"a3f9c21d04be"},{"provider":"container","name":"paste","current":"paste/app:stable (e3547da54e43)","blocked":"pinned by digest; the pin has to be moved by hand"},{"provider":"apt","name":"linux-image-generic","current":"6.8.0-48.48","target":"6.8.0-50.51","blocked":"kept back: installing it would add or remove other packages"}]}')" 200

echo "6. what is kept"
pb_stored "$DIR/stored"
check "the device is kept" "$(grep -c "^{\"device\":{\"id\":\"${A%.*}\"" "$DIR/stored")" 1
check "no device secret is kept in the clear" "$(grep -c "${A#*.}" "$DIR/stored")" 0
check "nor in the logs" "$(grep -r -c "${A#*.}" "$DIR/data" | grep -v ':0' | wc -l)" 0

echo "6b. a token for many machines"
curl -s -o /dev/null -b "$JAR" -d "csrf=$CSRF" -d "name=site:test" $URL/tags
many=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d many=1 -d "label=two desks" -d uses=2 -d days=7 -d "tag=site:test" $URL/add)
MANY=$(echo "$many" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
check "the page makes one and says what it is good for" "${#MANY} $(echo "$many" | grep -c 'This token enrolls up to 2 machines, for 7 days')" "32 1"
enroll() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 -H 'Content-Type: application/json' -d "{\"token\":\"$MANY\",\"hostname\":\"$1\"}" $URL/api/v1/enroll; }
check "two machines enroll with it, and a third is refused" "$(enroll desk-1) $(enroll desk-2) $(enroll desk-3)" "200 200 401"
check "the list of tokens no longer has it, used up" "$(curl -s -b "$JAR" $URL/add | grep -c 'two desks')" 0
check "both machines are listed" "$(curl -s -b "$JAR" "$URL/?q=desk-" | grep -c '<td class="name"><a href="/devices/')" 2
many=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d many=1 -d "label=to withdraw" -d uses=50 -d days=1 $URL/add)
MANY=$(echo "$many" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
check "another enrolls one machine and is counted" "$(enroll desk-4) $(curl -s -b "$JAR" $URL/add | grep -c '1 of 50 enrolled, 49 left')" "200 1"
TID=$(curl -s -b "$JAR" $URL/add | grep -B1 '<td class="name">to withdraw</td>' | sed -n 's/.*data-token-id="\([0-9a-f]*\)".*/\1/p' | head -1)
check "withdrawn, it enrolls nobody and is gone from the list" "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -d "csrf=$CSRF" $URL/add/tokens/$TID/withdraw) $(enroll desk-5) $(curl -s -b "$JAR" $URL/add | grep -c 'to withdraw')" "303 401 0"
check "the page never shows a token again" "$(curl -s -b "$JAR" $URL/add | grep -c "$MANY")" 0

if [ "$KEEP" != keep ]; then
	echo "6c. reached over TLS: the browser is held to this host"
	# A second portal, told that a proxy in front of it brings TLS. It has a
	# database and a folder of its own.
	first_database=$PATCHBREECH_DATABASE
	pb_database
	PORT2=$((PORT + 1000))
	URL2=http://127.0.0.1:$PORT2
	"$PB" portal --listen 127.0.0.1:$PORT2 --data "$DIR/tls" --behind-proxy >"$DIR/portal-tls.log" 2>&1 &
	PID2=$!
	PATCHBREECH_DATABASE=$first_database
	export PATCHBREECH_DATABASE
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code $URL2/login)" = 200 ] && break
		sleep 0.3
	done
	heads=$(curl -s -D - -o /dev/null --max-time 10 --data-urlencode "token@$DIR/tls/admin-token" $URL2/login | tr -d '\r')
	check "it tells a browser to use TLS for a year" "$(echo "$heads" | grep -ci '^strict-transport-security: max-age=31536000; includeSubDomains$')" 1
	check "its session cookie is for this host alone, over TLS, out of the reach of scripts" "$(echo "$heads" | grep -ci '^set-cookie: __Host-pb_session=[0-9a-f]*; Path=/; Max-Age=[0-9]*; HttpOnly; Secure; SameSite=Strict$')" 1
	S2=$(echo "$heads" | sed -n 's/^[Ss]et-[Cc]ookie: __Host-pb_session=\([0-9a-f]*\);.*/\1/p')
	check "under that name it signs in" "$(code -H "Cookie: __Host-pb_session=$S2" $URL2/account)" 200
	check "under the plain name it does not" "$(code -H "Cookie: pb_session=$S2" $URL2/account)" 303
	check "a portal without TLS says nothing of the kind" "$(curl -s -D - -o /dev/null --max-time 10 --data-urlencode "token@$DIR/data/admin-token" $URL/login | grep -ci 'strict-transport-security\|__Host-')" 0
	check "the content policy forbids plug-ins" "$(curl -s -D - -o /dev/null $URL/login | grep -c "object-src 'none'")" 1
	# Behind the proxy, failed sign-ins are counted by the address the proxy
	# names: ten from one pause that one and nobody else.
	for n in 1 2 3 4 5 6 7 8 9 10; do
		curl -s -o /dev/null --max-time 10 -H 'X-Forwarded-For: 203.0.113.9' -d "token=guess$n" $URL2/login
	done
	check "the address that failed ten times is paused" "$(curl -s --max-time 10 -H 'X-Forwarded-For: 203.0.113.9' --data-urlencode "token@$DIR/tls/admin-token" $URL2/login | grep -c 'Too many failed attempts')" 1
	check "and somebody at another address signs in meanwhile" "$(code -H 'X-Forwarded-For: 198.51.100.7' --data-urlencode "token@$DIR/tls/admin-token" $URL2/login)" 303
	kill "$PID2" 2>/dev/null
	wait "$PID2" 2>/dev/null

	echo "7. guessing is slowed"
	# The pause counts the failures of the last minute, and this test's own
	# refused requests above are among them. One of those can turn a minute
	# old between the last guess and a request made after it, which lifts
	# the pause for that one request. So what is held is what the guesses
	# themselves were told: ten failures pause sign-ins, and twelve guesses
	# in a row cannot all be let through.
	n=0
	told=0
	while [ $n -lt 12 ]; do
		curl -s --max-time 10 -d token=guess$n $URL/login | grep -q 'Too many failed attempts' && told=$((told + 1))
		n=$((n + 1))
	done
	check "of twelve wrong guesses in a row, some are told to wait" "$([ "$told" -ge 1 ] && echo told || echo "none of 12")" told
fi

[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
