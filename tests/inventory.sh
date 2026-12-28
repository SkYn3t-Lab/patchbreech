#!/bin/sh
# End-to-end test of the inventory: devices as assets, and their software.
#
#   sh tests/inventory.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, joins
# this machine with a real scan and two made-up devices, and checks the
# Inventory pages, their search, their spreadsheets and what is on disk.
# Installs nothing.
set -u
PB=${1:?usage: inventory.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${INVENTORY_TEST_PORT:-18505}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
atleast() { # description, actual, least
	if [ "$2" -ge "$3" ] 2>/dev/null; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want at least $3"; fails=$((fails + 1)); fi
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
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(get /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() { curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }

echo "1. this machine, from a real scan"
out=$(mint | "$PB" agent --portal $URL --enroll-file - --state "$DIR/agent.json" --once 2>&1)
check "the agent enrolled and reported" "$(echo "$out" | grep -c 'Reported')" 1
ME=$(get / | sed -n "s/.*href=\"\/devices\/\([0-9a-f]*\)\">$(hostname)<.*/\1/p" | head -1)
check "it is listed" "$([ -n "$ME" ] && echo yes)" yes
page=$(get /inventory)
check "the Inventory page shows it" "$(echo "$page" | count ">$(hostname)</a>")" 1
check "with a system that was read from it" "$(echo "$page" | grep -A3 ">$(hostname)</a>" | count 'data-label="System">[A-Za-z]')" 1
atleast "and software" "$(echo "$page" | sed -n "s/.*software?device=$ME\">\([0-9]*\)<.*/\1/p" | head -1)" 20
check "its own page shows its hardware and system" "$(get /devices/$ME | count 'Hardware and system')" 1
check "and leads to its packages, from the head of the page and from the box about the machine" "$(get /devices/$ME | count "href=\"/inventory/software?device=$ME\"")" 2
atleast "the software of one device opens" "$(get "/inventory/software?device=$ME" | count '<strong>')" 20
pb_stored "$DIR/stored"
check "its software is kept apart from the device's record" "$(grep -c "^{\"software\":{\"device\":\"$ME\",\"packages\":\[{\"kind\":" "$DIR/stored")" 1
check "and not in it" "$(grep "^{\"device\":{\"id\":\"$ME\"" "$DIR/stored" | grep -c '"software"')" 0
check "which says how much there is" "$(grep "^{\"device\":{\"id\":\"$ME\"" "$DIR/stored" | grep -c '"packages":[1-9]')" 1

echo "2. two made-up devices"
A=$(join web-01)
B=$(join db-01)
check "one reports hardware and software" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.27.0","interval":3600,"providers":["apt"],"updates":[],
 "asset":{"maker":"Dell Inc.","model":"Example Desktop 100","serial":"ABC1234","firmware":"1.31.0","system":"Ubuntu 24.04.5 LTS","system_id":"ubuntu","version":"24.04","kernel":"Linux 6.8.0-137-generic","cpu":"Intel Core i5-13500T","cores":20,"memory_mb":15921,"disks":[{"name":"nvme0n1","gb":477}],"nets":[{"name":"eth0","mac":"00:11:22:33:44:55","addrs":["192.0.2.17/24"]}]},
 "software":[{"kind":"apt","name":"openssl","version":"3.0.13-0ubuntu3.6"},{"kind":"apt","name":"curl","version":"8.5.0-2ubuntu10.7"},{"kind":"snap","name":"lxd","version":"5.21"}]}')" 200
check "the other is a guest with another version of one package" "$(report "$B" '{"hostname":"db-01","os":"linux","arch":"amd64","agent":"0.27.0","interval":3600,"providers":["dnf"],"updates":[],
 "asset":{"maker":"VMware, Inc.","model":"VMware20,1","virtual":"vmware","system":"Rocky Linux 9.4","system_id":"rocky","version":"9.4","cpu":"Intel Xeon","cores":2,"memory_mb":2048,"disks":[{"name":"sda","gb":20},{"name":"sdb","gb":2000}],"nets":[{"name":"ens192","mac":"00:0c:29:00:00:01","addrs":["192.0.2.31/24"]}]},
 "software":[{"kind":"rpm","name":"openssl","version":"3.2.2-6.el9"},{"kind":"rpm","name":"postgresql-server","version":"16.4-1"}]}')" 200
AID=${A%.*}
page=$(get /inventory)
check "three devices are listed" "$(echo "$page" | count 'class="name"><a href="/devices/')" 3
check "the maker and model show" "$(echo "$page" | count 'Dell Inc. Example Desktop 100')" 1
check "the serial number shows" "$(echo "$page" | count 'ABC1234')" 1
check "the guest is marked as one" "$(echo "$page" | grep -A2 '>db-01</a>' | count 'virtual: vmware')" 1
check "the machine that is not a guest is not" "$(echo "$page" | grep -A2 '>web-01</a>' | count 'virtual:')" 0
check "disks are added up" "$(echo "$page" | count '2.0 TB on 2 disks')" 1
check "memory is rounded to what was fitted" "$(echo "$page" | count '20 cores, 16 GB')" 1
check "searching by serial finds one" "$(get '/inventory?q=abc1234' | count 'class="name"><a href="/devices/')" 1
check "searching by address finds one" "$(get '/inventory?q=192.0.2.31' | count 'class="name"><a href="/devices/')" 1
check "searching for nothing known finds none" "$(get '/inventory?q=zzzz' | count 'No device matches')" 1

echo "3. software across devices"
page=$(get '/inventory/software?q=openssl')
check "a name on two systems is two lines, one for each kind" "$(echo "$page" | count '<strong>openssl</strong>')" 2
# This machine, scanned for real, may have openssl as well, so the count of
# the apt package is whatever the Devices page then shows.
check "each says on how many devices it is, and names none" "$(echo "$page" | count '<a href="/?of=software:apt|openssl">[0-9]* devices*</a>\|<a href="/?of=software:rpm|openssl">1 device</a>\|>web-01</a>\|>db-01</a>')" 2
apt=$(get '/?of=software:apt%7Copenssl')
rpm=$(get '/?of=software:rpm%7Copenssl')
check "the count of one kind leads to the devices that have it, and no other" "$(echo "$rpm" | grep -c '<td class="name"><a href="/devices/') $(echo "$rpm" | count '>db-01</a></td>') $(echo "$rpm" | count '<span class="chip on">with openssl installed</span>')" "1 1 1"
check "and of the other kind to as many devices as it said" "$(echo "$apt" | grep -c '<td class="name"><a href="/devices/') $(echo "$apt" | count '>web-01</a></td>') $(echo "$apt" | count '>db-01</a></td>')" "$(echo "$page" | sed -n 's/.*of=software:apt|openssl">\([0-9]*\) device.*/\1/p') 1 0"
check "a package nothing has leads to no device" "$(get '/?of=software:apt%7Cno-such-package' | grep -c '<td class="name"><a href="/devices/')" 0
check "choosing a kind narrows it" "$(get '/inventory/software?kind=rpm' | count '<strong>')" 2
check "one device's list is only its own" "$(get "/inventory/software?device=$AID" | count '<strong>')" 3
check "a device that is not one shows nothing of anyone's" "$(get '/inventory/software?device=../../portal' | count '<strong>')" 0
check "a second report replaces the list" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.27.0","providers":["apt"],"updates":[],"software":[{"kind":"apt","name":"openssl","version":"3.0.13-0ubuntu3.7"}]}')" 200
check "the old packages are gone" "$(get "/inventory/software?device=$AID" | count '<strong>')" 1
check "the hardware is kept when a report leaves it out" "$(get /inventory | count 'ABC1234')" 1
check "a report with no inventory at all keeps both" "$(report "$A" '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.20.0","providers":["apt"],"updates":[]}')" 200
check "the software is still there" "$(get "/inventory/software?device=$AID" | count '<strong>')" 1

echo "4. the spreadsheets, and who may look"
check "the devices download with a line each" "$(get /inventory.csv | grep -c '^[a-zA-Z0-9]')" 4
check "with the serial and the hardware address" "$(get /inventory.csv | grep -c '^web-01,Dell Inc.,Example Desktop 100,ABC1234,.*eth0 00:11:22:33:44:55')" 1
atleast "the software downloads with a line for each package" "$(get /inventory/software.csv | wc -l)" 20
check "and names the device, the kind, the name and the version" "$(get /inventory/software.csv | grep -c '^db-01,rpm,postgresql-server,16.4-1')" 1
check "the pages need a session" "$(code $URL/inventory)$(code $URL/inventory/software)$(code $URL/inventory.csv)$(code $URL/inventory/software.csv)" 303303303303
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=vera -d role=viewer -d password=viewer-password-123 -o /dev/null $URL/accounts
code -c "$DIR/vera" -d name=vera -d token=viewer-password-123 $URL/login >/dev/null
check "a viewer may read both" "$(code -b "$DIR/vera" $URL/inventory)$(code -b "$DIR/vera" $URL/inventory/software)" 200200
check "the navigation has Inventory" "$(get / | count 'href="/inventory"')" 1

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
