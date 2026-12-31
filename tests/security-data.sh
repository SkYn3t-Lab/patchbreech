#!/bin/sh
# End-to-end test of security data renewed by a real agent in throwaway
# containers: ClamAV's virus signatures (freshclam), Suricata's rules
# (suricata-update) and Pi-hole's blocklists (pihole updateGravity). Each is
# fetched first with its own tool, its date is then set back past the age at
# which patchbreech offers it, a job renews it with the same tool, and the date
# is current again. The containers are thrown away at the end.
#
#   sh tests/security-data.sh /path/to/patchbreech
#
# ClamAV's mirror limits how often one address may fetch the whole database,
# so its two large files are kept between runs in PB_CLAMAV_CACHE
# (/var/tmp/pb-clamav-cache by default) and only the daily file is fetched.
set -u
PB=$(readlink -f "${1:?usage: security-data.sh /path/to/patchbreech}")
. "$(dirname "$0")/database.sh"
pb_database

PORT=${PORTAL_TEST_PORT:-18491}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
CACHE=${PB_CLAMAV_CACHE:-/var/tmp/pb-clamav-cache}
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	docker rm -f pbtest-sigs pbtest-pihole >/dev/null 2>&1
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
await() {
	n=0
	while [ $n -lt 450 ]; do
		said=$(page "$1")
		if echo "$said" | grep -q "<span class=\"label [a-z]*\">$2</span>"; then return 0; fi
		# A run that failed does not come back.
		if echo "$said" | grep -q '<span class="label [a-z]*">failed</span>'; then return 1; fi
		sleep 2
		n=$((n + 1))
	done
	return 1
}
listed() { page "/devices/$1?q=$(echo "$2" | cut -d' ' -f1)" | grep -c "<strong>$2</strong>" | sed 's/^[1-9][0-9]*$/yes/'; }
enroll() {
	docker exec "$1" sh -c "echo $TOKEN >/enroll-token"
	docker exec -d "$1" /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2
	n=0
	dev=""
	while [ -z "$dev" ] && [ $n -lt 60 ]; do
		dev=$(page / | sed -n "s/.*href=\"\/devices\/\([0-9a-f]*\)\">$1<.*/\1/p" | head -1)
		sleep 2
		n=$((n + 1))
	done
	echo "$dev"
}
# checked device what -> asks the device what is behind and waits for the answer
checked() {
	job=$(post "/devices/$1/act" -d do=check)
	await "$job" done
	n=0
	while [ $n -lt 60 ] && [ "$(listed "$1" "$2")" != yes ]; do sleep 2; n=$((n + 1)); done
}
update() {
	job=$(post /jobs -d "title=$2" -d "device=$1" -d mode=match --data-urlencode "match=$2" -d when=now -d reboot=never)
	await "$job" done
	ended=$?
	check "the job for $2 finished" "$ended" 0
	# What the run said, when it did not finish well.
	[ "$ended" = 0 ] || page "$job" | sed 's/<[^>]*>/ /g' | tr -s ' \t' ' ' | grep -A4 -m3 -F "$2" | cut -c1-400
}
# age container file -> how many hours ago the file was last written
age() { echo $(( ($(date +%s) - $(docker exec "$1" stat -c %Y "$2")) / 3600 )); }

for image in ubuntu:noble pihole/pihole:latest; do
	docker image inspect $image >/dev/null 2>&1 || docker pull -q $image >/dev/null || { echo "CANNOT RUN: the image $image is not available"; exit 3; }
done
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.3
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d many=1 -d label=test -d uses=5 -d days=1 $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)

echo "1. a machine with ClamAV and Suricata, whose data is three days old"
docker run -d --name pbtest-sigs --hostname pbtest-sigs --network host -v "$PB":/patchbreech:ro ubuntu:noble sleep 7200 >/dev/null
inside() { docker exec pbtest-sigs sh -c "$1"; }
inside 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -qq -y ca-certificates clamav-freshclam suricata suricata-update >/dev/null' ||
	{ echo "CANNOT RUN: ClamAV and Suricata could not be installed from the Ubuntu archive"; exit 3; }
mkdir -p "$CACHE"
for f in main.cvd bytecode.cvd; do
	[ ! -s "$CACHE/$f" ] || docker cp "$CACHE/$f" pbtest-sigs:/var/lib/clamav/$f
done
inside 'chown -R clamav:clamav /var/lib/clamav && freshclam --quiet && ls /var/lib/clamav/daily.c[lv]d' >/dev/null ||
	{ echo "CANNOT RUN: freshclam could not fetch the virus database"; exit 3; }
for f in main.cvd bytecode.cvd; do
	[ -s "$CACHE/$f" ] || docker cp pbtest-sigs:/var/lib/clamav/$f "$CACHE/$f"
done
inside 'suricata-update -q --no-test >/dev/null 2>&1 && test -s /var/lib/suricata/rules/suricata.rules' ||
	{ echo "CANNOT RUN: suricata-update could not fetch the rules"; exit 3; }
DAILY=$(inside 'ls /var/lib/clamav/daily.c[lv]d | head -1')
RULES=/var/lib/suricata/rules/suricata.rules
inside "touch -d '3 days ago' $DAILY $RULES"
check "the virus database is three days old" "$(age pbtest-sigs "$DAILY")" 72
check "the rules are three days old" "$(age pbtest-sigs $RULES)" 72

echo "2. both are offered, and a job renews each"
DEV=$(enroll pbtest-sigs)
check "the machine is listed" "${#DEV}" 12
checked "$DEV" 'ClamAV virus signatures'
check "the virus signatures are offered" "$(listed "$DEV" 'ClamAV virus signatures')" yes
check "the rules are offered" "$(listed "$DEV" 'Suricata detection rules')" yes
update "$DEV" 'ClamAV virus signatures'
update "$DEV" 'Suricata detection rules'
DAILY=$(inside 'ls /var/lib/clamav/daily.c[lv]d | head -1')
check "the virus database is current" "$(age pbtest-sigs "$DAILY")" 0
check "the rules are current" "$(age pbtest-sigs $RULES)" 0
check "the rules are there" "$(inside "grep -c '^alert' $RULES" | sed 's/^[1-9][0-9]*$/yes/')" yes
job=$(post "/devices/$DEV/act" -d do=check)
await "$job" done
sleep 4
check "neither is offered again" "$(listed "$DEV" 'ClamAV virus signatures')$(listed "$DEV" 'Suricata detection rules')" 00

echo "3. Pi-hole, whose lists were last downloaded ten days ago"
docker run -d --name pbtest-pihole --hostname pbtest-pihole --network host -v "$PB":/patchbreech:ro \
	-e FTLCONF_dns_port=15353 -e FTLCONF_webserver_port=18482 -e FTLCONF_dns_listeningMode=LOCAL pihole/pihole:latest >/dev/null
n=0
# Its start builds the lists before it starts FTL. Nothing opens the database
# before then: sqlite3 would make an empty one, and the start would keep it.
until [ $n -ge 60 ] || docker logs pbtest-pihole 2>&1 | grep -q 'Starting pihole-FTL'; do sleep 3; n=$((n + 1)); done
[ "$(docker exec pbtest-pihole pihole-FTL sqlite3 -ni /etc/pihole/gravity.db "SELECT value FROM info WHERE property='updated';" 2>/dev/null)" -gt 0 ] 2>/dev/null || n=60
[ $n -lt 60 ] || { docker logs pbtest-pihole 2>&1 | grep -E '^ *\[' | tail -15; echo "CANNOT RUN: Pi-hole did not download its lists"; exit 3; }
docker exec pbtest-pihole pihole-FTL sqlite3 -ni /etc/pihole/gravity.db "UPDATE info SET value = strftime('%s','now') - 864000 WHERE property='updated';"
DEV=$(enroll pbtest-pihole)
check "the Pi-hole machine is listed" "${#DEV}" 12
checked "$DEV" 'Pi-hole blocklists'
check "the blocklists are offered" "$(listed "$DEV" 'Pi-hole blocklists')" yes
update "$DEV" 'Pi-hole blocklists'
stamp=$(docker exec pbtest-pihole pihole-FTL sqlite3 -ni /etc/pihole/gravity.db "SELECT value FROM info WHERE property='updated';")
check "the lists were downloaded just now" "$(( ($(date +%s) - stamp) / 3600 ))" 0
check "the lists hold domains" "$(docker exec pbtest-pihole pihole-FTL sqlite3 -ni /etc/pihole/gravity.db 'SELECT COUNT(*) FROM gravity;' | sed 's/^[1-9][0-9]*$/yes/')" yes

echo
[ $fails -eq 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
