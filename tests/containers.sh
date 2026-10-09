#!/bin/sh
# End-to-end test of the Containers page: what is installed inside the
# containers running on a device.
#
#   sh tests/containers.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and
# four throwaway containers on this machine's container engine: one built on
# Alpine, one on Ubuntu, one with no shell in it and one that is paused. A
# real agent then scans this machine once, and the test checks the
# Containers page against what each container's own package manager says:
# the page, its filters, the page of one container, the spreadsheet, the
# link from the device's page, and who may look. It installs nothing, and
# changes nothing in a container it did not start.
set -u
PB=${1:?usage: containers.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
PORT=${CONTAINERS_TEST_PORT:-18514}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
PRE=pbct-$$
ALPINE=alpine:3.20.0
UBUNTU=ubuntu:jammy-20240111
BARE=registry.k8s.io/pause:3.10
PID=
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
atleast() { # description, actual, least
	if [ "$2" -ge "$3" ] 2>/dev/null; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want at least $3"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
get() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
count() { grep -o "$1" | wc -l | tr -d ' '; }
finish() {
	[ -n "$PID" ] && kill "$PID" 2>/dev/null
	for c in alpine ubuntu bare paused; do
		docker rm -f "$PRE-$c" >/dev/null 2>&1
	done
	pb_databases_drop
	rm -rf "$DIR"
}
trap finish EXIT

if ! docker info >/dev/null 2>&1; then
	echo "CANNOT RUN: this test starts containers, and no container engine answers this account on this machine"
	exit 3
fi
for image in $ALPINE $UBUNTU $BARE; do
	if ! docker image inspect "$image" >/dev/null 2>&1 && ! docker pull -q "$image" >/dev/null 2>&1; then
		echo "CANNOT RUN: the image $image is not on this machine and could not be pulled"
		exit 3
	fi
done
# Each container is small, capped, and removed when the test ends however it ends.
run() { docker run -d --name "$PRE-$1" --memory 96m --network none "$2" $3 >/dev/null; }
if ! { run alpine $ALPINE "sleep 1200" && run ubuntu $UBUNTU "sleep 1200" && run bare $BARE "" && run paused $ALPINE "sleep 1200" && docker pause "$PRE-paused" >/dev/null; }; then
	echo "CANNOT RUN: the container engine did not start the test's own containers"
	exit 3
fi

pb_database
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.out" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(get /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() { curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }
# mine counts the rows of this test's own containers on a page.
mine() { count "\">$PRE-[a-z]*</a>"; }
# row prints the table row of one of this test's containers.
row() { grep -A5 "\">$PRE-$1</a>"; }
# inside prints how many packages a page's row says are in a container.
inside() { row "$1" | sed -n 's/.*data-label="Packages"><span class="count">\([0-9]*\)<.*/\1/p' | head -1; }

echo "1. nothing known yet"
check "the page opens" "$(code -b "$JAR" $URL/containers)" 200
check "and says no device has reported its containers" "$(get /containers | count 'No device has reported its containers yet')" 1
check "Inventory has it as a tab" "$(get /inventory | count '<a href="/containers">Containers</a>')" 1
check "the spreadsheet is only its first line" "$(get /containers.csv | wc -l | tr -d ' ')" 1

echo "2. this machine, from a real scan"
out=$(mint | "$PB" agent --portal $URL --enroll-file - --state "$DIR/agent.json" --once 2>&1)
check "the agent enrolled and reported" "$(echo "$out" | grep -c 'Reported')" 1
ME=$(get / | sed -n "s/.*href=\"\/devices\/\([0-9a-f]*\)\">$(hostname)<.*/\1/p" | head -1)
check "it is listed" "$([ -n "$ME" ] && echo yes)" yes
page=$(get /containers)
check "the four containers this test started are on the page" "$(echo "$page" | mine)" 4
check "each beside this machine" "$(echo "$page" | row '[a-z]*' | count "<a href=\"/devices/$ME\">$(hostname)</a>")" 4
check "with the image each runs from" "$(echo "$page" | row alpine | count ">$ALPINE<")$(echo "$page" | row ubuntu | count ">$UBUNTU<")$(echo "$page" | row bare | count ">$BARE<")" 111
check "what the first is built on, and its version" "$(echo "$page" | row alpine | count 'Alpine Linux v3.20 <span class="meta">version 3.20.0</span>')" 1
check "what the second is built on, and its version" "$(echo "$page" | row ubuntu | count 'Ubuntu 22.04.3 LTS <span class="meta">version 22.04</span>')" 1
APKS=$(docker exec "$PRE-alpine" apk info 2>/dev/null | wc -l | tr -d ' ')
DEBS=$(docker exec "$PRE-ubuntu" dpkg-query -W -f='${db:Status-Abbrev}\n' | grep -c '^ii')
atleast "apk itself lists packages in the first" "$APKS" 10
atleast "dpkg itself lists packages in the second" "$DEBS" 50
check "the page counts as many packages in the first as apk does" "$(echo "$page" | inside alpine)" "$APKS"
check "and as many in the second as dpkg does" "$(echo "$page" | inside ubuntu)" "$DEBS"
check "the one with no shell says so, and why" "$(echo "$page" | row bare | count '<span class="label">no shell</span> <span class="meta">There is no shell in this container')" 1
check "the paused one says so, and why" "$(echo "$page" | row paused | count '<span class="label warn">not read</span> <span class="meta">The container is paused')" 1
check "neither is given a count of packages" "$(echo "$page" | inside bare)$(echo "$page" | inside paused)" ""

echo "3. filters"
check "by a piece of a name" "$(get "/containers?q=$PRE" | mine)" 4
check "by a whole name" "$(get "/containers?q=$PRE-ubuntu" | mine)" 1
check "by an image" "$(get "/containers?q=jammy-20240111" | row ubuntu | mine)" 1
check "by device" "$(get "/containers?device=$ME&q=$PRE" | mine)" 4
check "by device, and the page names it" "$(get "/containers?device=$ME" | count "The containers running on <a href=\"/devices/$ME\">")" 1
check "a device that is not one shows nothing" "$(get '/containers?device=../../portal' | mine)" 0
check "by system" "$(get "/containers?system=Alpine%20Linux%20v3.20&q=$PRE" | mine)" 1
check "those built on nothing known" "$(get "/containers?system=not%20known&q=$PRE" | mine)" 2
check "those that could not be read" "$(get "/containers?show=unread&q=$PRE" | mine)" 2
check "by a package inside, which the row then names" "$(get "/containers?q=musl-utils" | row alpine | count 'has musl-utils ')" 1
check "a package only the other has does not find the first" "$(get "/containers?q=libc6&device=$ME" | row alpine | mine)" 0
check "a search that finds nothing says so" "$(get '/containers?q=zzzzzz' | count 'Nothing matches')" 1
check "the filters are links and one form, with no script" "$(echo "$page" | count '<script')" 0

echo "4. one container"
CID=$(echo "$page" | sed -n "s/.*href=\"\/containers\/$ME\/\([0-9a-f]*\)\">$PRE-alpine<.*/\1/p" | head -1)
check "its ID is the engine's own" "$CID" "$(docker inspect --format '{{.Id}}' "$PRE-alpine")"
one=$(get "/containers/$ME/$CID")
check "its page opens" "$(code -b "$JAR" "$URL/containers/$ME/$CID")" 200
check "and lists every package" "$(echo "$one" | count '<td class="wrap"><strong>')" "$APKS"
MUSL=$(docker exec "$PRE-alpine" apk info -v 2>/dev/null | sed -n 's/^musl-\([0-9].*\)$/\1/p' | head -1)
check "with the version apk gives" "$(echo "$one" | grep -A1 '<strong>musl</strong>' | count ">$MUSL<")" 1
check "filtered by a name" "$(get "/containers/$ME/$CID?q=musl" | count '<td class="wrap"><strong>')" "$(docker exec "$PRE-alpine" apk info 2>/dev/null | grep -c musl)"
UID2=$(echo "$page" | sed -n "s/.*href=\"\/containers\/$ME\/\([0-9a-f]*\)\">$PRE-ubuntu<.*/\1/p" | head -1)
LIBC=$(docker exec "$PRE-ubuntu" dpkg-query -W -f='${Version}' libc6)
check "the other's page gives the version dpkg gives" "$(get "/containers/$ME/$UID2?q=libc6" | grep -A1 '<strong>libc6</strong>' | count ">$LIBC<")" 1
BID=$(echo "$page" | sed -n "s/.*href=\"\/containers\/$ME\/\([0-9a-f]*\)\">$PRE-bare<.*/\1/p" | head -1)
check "the page of the one with no shell says its packages are not listed" "$(get "/containers/$ME/$BID" | count 'Its packages are not listed: no shell.')" 1
check "a container nobody reports is not found" "$(code -b "$JAR" "$URL/containers/$ME/0000")$(code -b "$JAR" "$URL/containers/0000000000000000/$CID")" 404404

echo "5. the spreadsheet, and the device's own page"
sheet=$(get /containers.csv)
check "a line for each package of the first" "$(echo "$sheet" | grep -c ",$PRE-alpine,$CID,$ALPINE,")" "$APKS"
check "with the system, the reading and the package" "$(echo "$sheet" | grep ",$PRE-alpine,$CID,$ALPINE," | grep -c ",Alpine Linux v3.20,3.20.0,read,,.*,$APKS,apk,musl,$MUSL\$")" 1
check "a line for each package of the second" "$(echo "$sheet" | grep -c ",$PRE-ubuntu,$UID2,$UBUNTU,")" "$DEBS"
check "one line for a container that could not be read, with why" "$(echo "$sheet" | grep ",$PRE-paused," | grep -c ',not read,"\{0,1\}The container is paused')" 1
check "the spreadsheet of one container is that container's" "$(get "/containers.csv?device=$ME&container=$CID" | wc -l | tr -d ' ')" "$((APKS + 1))"
dev=$(get /devices/$ME)
check "the device's page leads to its containers" "$(echo "$dev" | count "<a href=\"/containers?device=$ME\">[0-9]* running at the last report</a>")" 1
atleast "and says how many could not be read" "$(echo "$dev" | sed -n 's/.*running at the last report<\/a>, \([0-9]*\) of them not read.*/\1/p' | head -1)" 2

echo "6. a device with no engine, one with nothing running, and who may look"
check "a made-up device that says nothing of containers" "$(P=$(join plain-01); echo "${P%.*}" >"$DIR/plain"; report "$P" '{"hostname":"plain-01","os":"linux","arch":"amd64","agent":"0.37.0","interval":3600,"providers":["apt"],"updates":[]}')" 200
E=$(join idle-01)
check "and one whose engine runs nothing" "$(report "$E" '{"hostname":"idle-01","os":"linux","arch":"amd64","agent":"0.37.0","interval":3600,"providers":["container"],"updates":[],"inside":{"containers":[]}}')" 200
page=$(get /containers)
check "the second can be chosen, with nothing running" "$(echo "$page" | count ">idle-01 (0)</option>")" 1
check "the first cannot: it reports no containers at all" "$(echo "$page" | count ">plain-01 (")" 0
check "the second's own page says none was running" "$(get /devices/${E%.*} | count 'None was running at the last report.')" 1
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=vera -d role=viewer -d password=viewer-password-123 -o /dev/null $URL/accounts
code -c "$DIR/vera" -d name=vera -d token=viewer-password-123 $URL/login >/dev/null
check "the pages need a session" "$(code $URL/containers)$(code $URL/containers.csv)$(code "$URL/containers/$ME/$CID")" 303303303
check "a viewer may read all three" "$(code -b "$DIR/vera" $URL/containers)$(code -b "$DIR/vera" $URL/containers.csv)$(code -b "$DIR/vera" "$URL/containers/$ME/$CID")" 200200200
check "a role is made that reads devices and not the inventory" "$(code -b "$JAR" -d "csrf=$CSRF" -d name=patcher -d p_devices=read -d p_keys=write $URL/roles)" 303
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=pat -d role=patcher -d password=patcher-password-123 -o /dev/null $URL/accounts
code -c "$DIR/pat" -d name=pat -d token=patcher-password-123 $URL/login >/dev/null
check "it is refused all three" "$(code -b "$DIR/pat" $URL/containers)$(code -b "$DIR/pat" $URL/containers.csv)$(code -b "$DIR/pat" "$URL/containers/$ME/$CID")" 403403403
check "its menu does not have the page" "$(curl -s -b "$DIR/pat" $URL/ | count 'href="/containers"')" 0
check "and the device's page, which it may open, does not lead there" "$(code -b "$DIR/pat" $URL/devices/$ME)$(curl -s -b "$DIR/pat" $URL/devices/$ME | count '/containers')" 2000
check "an API key is not taken on the page" "$(code -H 'Authorization: Bearer pb_0123456789abcdef_0123456789abcdef' $URL/containers)" 303
# js expression -> the expression applied to the JSON on standard input, as text
js() { python3 -I -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
# key jar [what the form sends] -> an API key of the account signed in there
key() {
	jar=$1; shift
	c=$(curl -s -b "$jar" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
	curl -s -b "$jar" -d "csrf=$c" -d label=report -d ends=never -d where=all "$@" $URL/account/keys | grep -o 'pb_[0-9a-f]*_[0-9a-f]*' | head -1
}
api() { curl -s --max-time 10 -H "Authorization: Bearer $1" "$URL/api/v2$2"; }
KEY=$(key "$DIR/vera" -d p_inventory=read)
ans=$(api "$KEY" /containers)
check "the API gives a key that reads the inventory this test's four containers" "$(echo "$ans" | js "' '.join(sorted(c['name'][len('$PRE-'):] for c in d['containers'] if c['name'].startswith('$PRE-')))")" "alpine bare paused ubuntu"
check "each with its state" "$(echo "$ans" | js "' '.join(sorted(c['name'][len('$PRE-'):] + ':' + c['state'] for c in d['containers'] if c['name'].startswith('$PRE-')))")" "alpine:read bare:no-shell paused:not-read ubuntu:read"
check "as many packages in the first as apk counts, and in the second as dpkg" "$(echo "$ans" | js "' '.join(str(c['packages']) for c in sorted(d['containers'], key=lambda c: c['name']) if c['name'] in ('$PRE-alpine', '$PRE-ubuntu'))")" "$APKS $DEBS"
check "the engine's own ID, the image and what it is built on" "$(echo "$ans" | js "[c['id'] + ' ' + c['image'] + ' ' + c['system_id'] + ' ' + c['device_id'] for c in d['containers'] if c['name'] == '$PRE-alpine'][0]")" "$CID $ALPINE alpine $ME"
check "the whole list does not carry the packages themselves" "$(echo "$ans" | js "sum(1 for c in d['containers'] if 'installed' in c)")" 0
check "the device whose engine runs nothing is among the devices, with none" "$(echo "$ans" | js "[h['containers'] for h in d['devices'] if h['device'] == 'idle-01'][0]")" 0
check "the one that reports no containers is not" "$(echo "$ans" | js "sum(1 for h in d['devices'] if h['device'] == 'plain-01')")" 0
own=$(api "$KEY" "/devices/$ME/containers")
check "one device's containers come with what is installed in each" "$(echo "$own" | js "[len(c['installed']) for c in d['containers'] if c['name'] == '$PRE-alpine'][0]")" "$APKS"
check "at the version apk gives" "$(echo "$own" | js "[p['version'] for c in d['containers'] if c['name'] == '$PRE-alpine' for p in c['installed'] if p['name'] == 'musl'][0]")" "$MUSL"
check "and at the version dpkg gives" "$(echo "$own" | js "[p['version'] for c in d['containers'] if c['name'] == '$PRE-ubuntu' for p in c['installed'] if p['name'] == 'libc6'][0]")" "$LIBC"
check "a device with nothing running reported, and has none" "$(api "$KEY" "/devices/${E%.*}/containers" | js "str(d['reported']) + ' ' + str(len(d['containers']))")" "True 0"
check "a device that says nothing of containers did not" "$(api "$KEY" "/devices/$(cat "$DIR/plain")/containers" | js "str(d['reported']) + ' ' + str(len(d['containers']))")" "False 0"
check "a device that is not one is not found" "$(code -H "Authorization: Bearer $KEY" $URL/api/v2/devices/0000000000000000/containers)" 404
PKEY=$(key "$DIR/pat" -d p_devices=read)
check "both keys were made" "$([ -n "$KEY" ] && [ -n "$PKEY" ] && echo yes)" yes
check "a key whose owner's role is without the inventory is refused both, and told why" "$(api "$PKEY" /containers | js 'd["error"]')$(code -H "Authorization: Bearer $PKEY" "$URL/api/v2/devices/$ME/containers")" "this key's account has the role patcher, which does not have the permission inventory at the level read403"
LKEY=$(key "$DIR/vera" -d p_devices=read)
check "so is a key made without it by somebody who has it" "$(api "$LKEY" /containers | js 'd["error"]')$(code -H "Authorization: Bearer $LKEY" "$URL/api/v2/devices/$ME/containers")" "this key needs the permission inventory at the level read, and has no access to it403"

echo "7. a container that is gone, and one that can be read again"
docker rm -f "$PRE-ubuntu" >/dev/null 2>&1
docker unpause "$PRE-paused" >/dev/null 2>&1
out=$("$PB" agent --portal $URL --state "$DIR/agent.json" --once 2>&1)
check "the agent reported again" "$(echo "$out" | grep -c 'Reported')" 1
page=$(get "/containers?q=$PRE")
check "the removed container is gone from the page" "$(echo "$page" | mine)" 3
check "and from the spreadsheet" "$(get /containers.csv | grep -c ",$PRE-ubuntu,")" 0
check "its own page is no longer found" "$(code -b "$JAR" "$URL/containers/$ME/$UID2")" 404
check "the one that was paused is now read" "$(echo "$page" | inside paused)" "$APKS"
check "the test's containers were only read: nothing was written in the first" "$(docker diff "$PRE-alpine" | wc -l | tr -d ' ')" 0

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
