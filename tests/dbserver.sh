#!/bin/sh
# End-to-end test of the portal against a PostgreSQL server that this test
# starts, stops and cuts off itself.
#
#   sh tests/dbserver.sh /path/to/patchbreech
#
# It starts the PostgreSQL project's own image (PB_DBSERVER_IMAGE, by default
# postgres:18) in a throwaway container on a loopback port, with a
# certificate from an authority made for the occasion, and proves:
#
#   1. the portal reaches its database over TLS with sslmode=verify-full and
#      that authority; it refuses, in words, a certificate for another name
#      and one from another authority; and it refuses sslmode=require unless
#      the address says what it does about a machine in between
#   2. an agent whose report and whose job's result the portal could not
#      take, because the server was stopped, delivers each exactly once when
#      the server is back, and what the job did was done once
#   3. the server is stopped and started while devices report and an
#      operator works: changes are refused in words, pages are still served
#      and show nothing that is not stored, the portal carries on by itself,
#      and nothing that was answered is lost
#   4. the same when packets to the server are dropped for a minute, which
#      needs sudo and iptables; the rule is removed afterward
#   5. the same when the server's disk is full for half a minute
#   6. a server that stands still for seven seconds is waited for
#   7. a server that stands still for twelve, with a change being saved in
#      them, costs that one change and no reading back of everything
#
# Needs a container engine and openssl. It takes about five minutes.
set -u
PB=${1:?usage: dbserver.sh /path/to/patchbreech}
IMAGE=${PB_DBSERVER_IMAGE:-postgres:18}
PORT=${DBSERVER_TEST_PORT:-18590}
DBPORT=$((PORT + 9))
NAME=pbt-dbserver
DIR=$(mktemp -d /tmp/pbdb-XXXXXX)
PIDS=""
fails=0
cut=no

cannot() {
	echo "CANNOT RUN: $1"
	exit 3
}
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
atleast() { # description, actual, least
	if [ "$2" -ge "$3" ] 2>/dev/null; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want at least $3"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
uncut() {
	[ "$cut" = yes ] && sudo -n iptables -D OUTPUT -p tcp -d 127.0.0.1 --dport "$DBPORT" -j DROP 2>/dev/null
	cut=no
}
finish() {
	touch "$DIR/stop"
	uncut
	for pid in $PIDS; do kill "$pid" 2>/dev/null; done
	wait 2>/dev/null
	docker rm -f -v "$NAME" >/dev/null 2>&1
	[ -n "${DISK:-}" ] && sudo -n umount "$DIR/disk"
	rm -rf "$DIR"
}
trap finish EXIT
trap 'exit 143' INT TERM HUP
[ -x "$PB" ] || cannot "$PB is not a program"
command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1 || cannot "no container engine (docker) that answers this user"
command -v openssl >/dev/null 2>&1 || cannot "no openssl on this machine to make the server's certificate with"

# Two authorities, and a server certificate from the first, for 127.0.0.1
# and no name: reached as "localhost" it is a certificate for another name.
mkdir "$DIR/server"
(
	cd "$DIR" || exit 1
	openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=pbt test authority" -keyout ca.key -out server/ca.pem 2>/dev/null || exit 1
	openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=pbt other authority" -keyout other.key -out other.pem 2>/dev/null || exit 1
	openssl req -newkey rsa:2048 -nodes -subj "/CN=pbt test server" -keyout server/server.key -out server.csr 2>/dev/null || exit 1
	printf 'subjectAltName=IP:127.0.0.1\n' >san.cnf
	openssl x509 -req -in server.csr -CA server/ca.pem -CAkey ca.key -CAcreateserial -days 2 -extfile san.cnf -out server/server.crt 2>/dev/null || exit 1
) || cannot "openssl could not make the test certificates"
chmod 755 "$DIR" "$DIR/server"
chmod 644 "$DIR/server/ca.pem" "$DIR/server/server.crt"
PASSWORD=$(openssl rand -hex 16)
docker image inspect "$IMAGE" >/dev/null 2>&1 || docker pull -q "$IMAGE" >/dev/null 2>&1 || cannot "the image $IMAGE could not be fetched"
docker rm -f -v "$NAME" >/dev/null 2>&1
docker run --rm -v "$DIR/server:/c" "$IMAGE" sh -c 'chown postgres /c/server.key && chmod 600 /c/server.key' || cannot "the server's key could not be handed to the container's postgres user"
# Where sudo allows, the server keeps its files in a place of a fixed
# size, which outlasts the container being stopped, so that the last part
# of this test can fill it.
DISK=""
if sudo -n true 2>/dev/null && mkdir "$DIR/disk" && sudo -n mount -t tmpfs -o size=600m,mode=1777 tmpfs "$DIR/disk"; then
	DISK="-v $DIR/disk:/var/lib/postgresql"
fi
# shellcheck disable=SC2086
docker run -d --name "$NAME" --memory 512m $DISK -e POSTGRES_PASSWORD="$PASSWORD" -p "127.0.0.1:$DBPORT:5432" -v "$DIR/server:/etc/pbt:ro" "$IMAGE" \
	-c ssl=on -c ssl_cert_file=/etc/pbt/server.crt -c ssl_key_file=/etc/pbt/server.key >/dev/null || cannot "the container $NAME did not start"
serverup() {
	for _ in $(seq 1 90); do
		docker exec "$NAME" pg_isready -q -h 127.0.0.1 2>/dev/null && return 0
		sleep 1
	done
	return 1
}
serverup || cannot "PostgreSQL in $IMAGE did not come up within 90 seconds"
echo "PostgreSQL: $(docker exec "$NAME" psql -U postgres -Atc 'show server_version')"

# Every database this test makes is reached with verify-full and the first
# authority, because that is the address they are made from.
export PATCHBREECH_TEST_DATABASE="postgres://postgres:$PASSWORD@127.0.0.1:$DBPORT/postgres?sslmode=verify-full&sslrootcert=$DIR/server/ca.pem"
. "$(dirname "$0")/database.sh"
trap finish EXIT
pb_database

start() { # port name [portal flags]
	port=$1 name=$2
	shift 2
	"$PB" portal --listen 127.0.0.1:$port --data "$DIR/$name" "$@" >>"$DIR/$name.out" 2>&1 &
	PID=$!
	PIDS="$PIDS $PID"
	for _ in $(seq 1 100); do
		[ "$(code http://127.0.0.1:$port/login)" = 200 ] && return 0
		kill -0 "$PID" 2>/dev/null || return 1
		sleep 0.2
	done
	return 1
}
stop() {
	kill "$1" 2>/dev/null
	wait "$1" 2>/dev/null
}
signin() { # url name jar
	curl -s -o /dev/null -c "$3" --data-urlencode "token@$DIR/$2/admin-token" "$1/login"
	CSRF=$(curl -s -b "$3" "$1/add" | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
}
mint() { curl -s -b "$2" -d "csrf=$CSRF" "$1/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() { # url jar hostname -> "id.secret"
	curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint "$1" "$2")\",\"hostname\":\"$3\"}" "$1/api/v1/enroll" |
		sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'
}
refused() { # name, address: a portal with that address must stop, in words
	PATCHBREECH_DATABASE=$2 "$PB" portal --listen 127.0.0.1:$((PORT + 8)) --data "$DIR/$1" >"$DIR/$1.out" 2>&1
	echo "$?$(grep -c 'level=fatal msg="The portal did not start' "$DIR/$1.out")$(grep -c "$PASSWORD" "$DIR/$1.out")"
}

echo "1. the database over TLS"
start $PORT tls
check "the portal starts with verify-full and the authority's file" "$?$(grep -c 'msg="The portal keeps its state in PostgreSQL".*encrypted="\{0,1\}verify-full' "$DIR/tls.out")" 01
check "the server says the connection is encrypted" "$(docker exec "$NAME" psql -U postgres -Atc "select count(*) > 0 from pg_stat_ssl s join pg_stat_activity a using (pid) where a.datname like 'pbt\\_%' and s.ssl")" t
stop "$PID"
OTHERNAME=$(echo "$PATCHBREECH_DATABASE" | sed 's/@127\.0\.0\.1:/@localhost:/')
check "a certificate for another name stops it, in words" "$(refused name "$OTHERNAME")" 110
check "which say what is wrong" "$(grep -c -i 'certificate' "$DIR/name.out")" 1
OTHERCA=$(echo "$PATCHBREECH_DATABASE" | sed "s|sslrootcert=.*|sslrootcert=$DIR/other.pem|")
check "a certificate from another authority stops it, in words" "$(refused authority "$OTHERCA")$(grep -c -i 'certificate' "$DIR/authority.out")" 1101
NOCA=$(echo "$PATCHBREECH_DATABASE" | sed 's/&sslrootcert=.*//')
check "with no authority named, this machine's own are asked, and they do not know this one" "$(refused system "$NOCA")" 110
REQUIRE=$(echo "$PATCHBREECH_DATABASE" | sed 's/sslmode=verify-full.*/sslmode=require/')
check "sslmode=require alone stops it" "$(refused require "$REQUIRE")" 110
check "saying why, and what to use" "$(grep -c 'sslmode=require, which encrypts the connection without proving which server answers.*Use sslmode=verify-full' "$DIR/require.out")" 1
(umask 077 && printf '%s\n' "$REQUIRE&channel_binding=require" >"$DIR/bound-address" && printf '%s\n' "$REQUIRE&channel_binding=prefer" >"$DIR/gap-address")
start $((PORT + 1)) bound --database-file "$DIR/bound-address"
check "sslmode=require with the sign-in bound to the connection starts" "$?" 0
stop "$PID"
start $((PORT + 1)) bound --database-file "$DIR/gap-address"
check "and so does an address that accepts the gap in so many words" "$?" 0
stop "$PID"
"$PB" portal backup "$DIR/over-tls.backup" >/dev/null 2>&1
check "a backup is made over the same connection" "$?$(grep -c '^{"portal":' "$DIR/over-tls.backup")" 01

# load url jar: four devices report in a row and an operator makes tags,
# each numbered, until $DIR/stop-load is there.
load() {
	U=$1 J=$2
	rm -f "$DIR"/reports.* "$DIR/tags.log" "$DIR/stop-load"
	LOOPS=""
	for n in 1 2 3 4; do
		who=$(join "$U" "$J" "load-$n")
		(
			i=0
			while [ ! -e "$DIR/stop" ] && [ ! -e "$DIR/stop-load" ]; do
				i=$((i + 1))
				c=$(code -H "Authorization: Bearer $who" -H 'Content-Type: application/json' -d "{\"hostname\":\"load-$n\",\"os\":\"linux\",\"arch\":\"amd64\",\"agent\":\"n$i\",\"providers\":[\"apt\"],\"updates\":[]}" "$U/api/v1/report")
				echo "$i $c" >>"$DIR/reports.$n"
			done
		) &
		LOOPS="$LOOPS $!"
	done
	(
		i=0
		while [ ! -e "$DIR/stop" ] && [ ! -e "$DIR/stop-load" ]; do
			i=$((i + 1))
			c=$(code -b "$J" -d "csrf=$CSRF" -d "name=made-$i" -d kind=manual "$U/tags")
			echo "$i $c" >>"$DIR/tags.log"
		done
	) &
	LOOPS="$LOOPS $!"
}
# outage what, away command, back command, seconds away, port: the load
# runs across it, and everything is checked.
outage() {
	what=$1 away=$2 back=$3 seconds=$4 port=$5 reads=${6:-}
	pb_database
	U=http://127.0.0.1:$port
	start "$port" "$what" || { check "a portal starts" no yes; return; }
	P=$PID
	J=$DIR/$what.jar
	signin "$U" "$what" "$J"
	load "$U" "$J"
	sleep 3
	eval "$away"
	sleep "$seconds"
	check "a change is refused, with 503 and when to come back" "$(curl -s -D - -o "$DIR/refused" --max-time 20 -b "$J" -d "csrf=$CSRF" -d name=meanwhile -d kind=manual "$U/tags" | tr -d '\r' | grep -c -E '^HTTP/1.1 503|^Retry-After: 5')" 2
	check "in words" "$(grep -c '^The portal cannot save to its database, so nothing can be changed at the moment and this was not saved' "$DIR/refused")" 1
	check "pages are still served" "$(code -b "$J" "$U/")$(code -b "$J" "$U/tags")$(code -b "$J" "$U/activity")" 200200200
	# A server that still answers is still read: the record comes from it.
	if [ -z "$reads" ]; then
		check "the activity record says it shows what is held in memory" "$(curl -s --max-time 20 -b "$J" "$U/activity" | grep -c 'cannot reach its database just now, so these are the lines it holds in memory')" 1
	fi
	curl -s -b "$J" "$U/tags" | grep -o '>made-[0-9]*<' | tr -d '<>' | sort -u >"$DIR/shown"
	curl -s -b "$J" "$U/activity" | grep -o 'Made tag made-[0-9]*' | sed 's/.* //' | sort -u >>"$DIR/shown"
	eval "$back"
	again=no
	for _ in $(seq 1 120); do
		if [ "$(code -b "$J" -d "csrf=$CSRF" -d name=back-again -d kind=manual "$U/tags")" = 303 ]; then
			again=yes
			break
		fi
		sleep 0.5
	done
	check "when the server is back, changes are taken again" "$again" yes
	sleep 3
	touch "$DIR/stop-load"
	wait $LOOPS
	check "by the same portal, never restarted" "$(kill -0 "$P" 2>/dev/null && echo running)$(grep -c 'portal listening on' "$DIR/$what.out")" running1
	if [ -z "$reads" ]; then
		check "which says so in its log" "$(grep -c 'msg="The database answers again' "$DIR/$what.out")" 1
	else
		# It answers all the while, so the portal carries on, fails again,
		# and leaves it alone for longer each time: a few times, not hundreds.
		mended=$(grep -c 'msg="The database answers again' "$DIR/$what.out")
		check "which tried to carry on a few times at most ($mended)" "$([ "$mended" -ge 1 ] && [ "$mended" -le 8 ] && echo few)" few
		# Whether a full server can be read back at all while it is full
		# depends on how full: when it was, more than once, the portal
		# says what kind of trouble that is.
		if [ "$mended" -gt 1 ]; then
			atleast "and says that the database answers and cannot be written to" "$(grep -c 'has not taken a change again: it answers, and cannot be written to' "$DIR/$what.out")" 1
		fi
	fi
	pb_stored "$DIR/$what.backup"
	for n in 1 2 3 4; do
		atleast "device $n was refused while the server was away" "$(grep -c -E ' (503|000)$' "$DIR/reports.$n")" 1
		check "device $n was never answered anything but yes, come back, or nothing" "$(grep -c -v -E ' (200|503|000)$' "$DIR/reports.$n")" 0
		last=$(awk '$2 == 200 { n = $1 } END { print n }' "$DIR/reports.$n")
		check "the last report device $n was answered is the one that is kept" "$(tail -1 "$DIR/reports.$n" | cut -d' ' -f2)$(grep -c "^{\"device\":{.*\"name\":\"load-$n\".*\"agent\":\"n$last\"" "$DIR/$what.backup")" 2001
	done
	lost=0
	for i in $(awk '$2 == 303 { print $1 }' "$DIR/tags.log"); do
		grep -q "^{\"tag\":{\"name\":\"made-$i\"" "$DIR/$what.backup" || lost=$((lost + 1))
	done
	atleast "the operator made tags before and after" "$(grep -c ' 303$' "$DIR/tags.log")" 2
	check "every tag the operator was told is made, is kept" "$lost" 0
	check "the operator was never answered anything but yes, come back, or nothing" "$(grep -c -v -E ' (303|503|000)$' "$DIR/tags.log")" 0
	unstored=0
	for name in $(sort -u "$DIR/shown"); do
		grep -q "^{\"tag\":{\"name\":\"$name\"" "$DIR/$what.backup" || unstored=$((unstored + 1))
	done
	atleast "pages showed tags while the server was away" "$(sort -u "$DIR/shown" | wc -l)" 1
	check "and none that is not stored" "$unstored" 0
	check "nor is the change made meanwhile anywhere" "$(grep -c '"name":"meanwhile"' "$DIR/$what.backup")$(curl -s -b "$J" "$U/tags" | grep -c '>meanwhile<')" 00
	stop "$P"
}

echo "2. an agent, while the server is stopped"
pb_database
U=http://127.0.0.1:$((PORT + 2))
start $((PORT + 2)) agent
AP=$PID
J=$DIR/agent.jar
signin "$U" agent "$J"
mint "$U" "$J" >"$DIR/enroll-token"
"$PB" agent --portal "$U" --enroll-file "$DIR/enroll-token" --state "$DIR/agent.json" --poll 2 --interval 3600 --allow-scripts --no-inside >"$DIR/agent.log" 2>&1 &
AGENT=$!
PIDS="$PIDS $AGENT"
DEV=""
for _ in $(seq 1 150); do
	DEV=$(curl -s -b "$J" "$U/" | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)">'"$(hostname)"'<.*/\1/p' | head -1)
	[ -n "$DEV" ] && grep -q 'Reported' "$DIR/agent.log" && break
	sleep 1
done
check "the agent enrolled and reported" "$([ -n "$DEV" ] && echo yes)$(grep -c 'Reported' "$DIR/agent.log")" yes1
curl -s -o /dev/null -b "$J" -d "csrf=$CSRF" -d name=slow --data-urlencode "body=sleep 8; echo ran >>$DIR/ran" -d shell=sh "$U/scripts"
SCRIPT=$(curl -s -b "$J" "$U/scripts" | sed -n 's/.*name="pre_script" value="\([0-9a-f]*\)".*/\1/p' | head -1)
[ -n "$SCRIPT" ] || SCRIPT=$(curl -s -b "$J" "$U/jobs/new" | sed -n 's/.*name="pre_script" value="\([0-9a-f]*\)".*/\1/p' | head -1)
JOB=$(curl -s -b "$J" -o /dev/null -D - -d "csrf=$CSRF" -d 'title=Slow and once' -d "device=$DEV" -d mode=none -d "pre_script=$SCRIPT" -d when=now -d reboot=never "$U/jobs" | tr -d '\r' | sed -n 's/^Location: //p')
check "a job with a script is made for it" "$([ -n "$SCRIPT" ] && [ -n "$JOB" ] && echo yes)" yes
for _ in $(seq 1 60); do
	grep -q 'Starting job' "$DIR/agent.log" && break
	sleep 0.5
done
check "the agent takes the job" "$(grep -c 'Starting job .*Slow and once' "$DIR/agent.log")" 1
docker stop "$NAME" >/dev/null
STOPPED=$(date +%s)
# The agent reports before it hands a result over, and a report is a scan
# of this machine: where apt updates are pending, the scan reads what they
# fix from their changelogs for up to a minute, each time until it has read
# them all. So the result is refused more than a minute after the job, and
# a wait of a minute passed only on a machine with little pending.
for _ in $(seq 1 180); do
	grep -q 'Result not delivered; it will be sent again' "$DIR/agent.log" && break
	sleep 1
done
if ! grep -q 'Result not delivered; it will be sent again: the portal answered 503' "$DIR/agent.log"; then
	# Why: everything the agent has said.
	echo "        $(($(date +%s) - STOPPED)) seconds after the database was stopped, the agent has said:"
	tail -40 "$DIR/agent.log" | cut -c1-230 | sed 's/^/        the agent says: /'
fi
# At least once: the portal says when to come back, and the agent does.
atleast "its report is not taken while the server is stopped, and it is told to send it again later" "$(grep -c 'level=warn msg="Report not delivered: the portal asked for it to be sent again later" .*the portal answered 503' "$DIR/agent.log")" 1
atleast "nor its result, which it keeps" "$(grep -c 'Result not delivered; it will be sent again: the portal answered 503' "$DIR/agent.log")" 1
check "the portal shows the run as still under way, which is what is stored" "$(curl -s -b "$J" "$U$JOB" | grep -c '<span class="label [a-z]*">running</span>')" 1
docker start "$NAME" >/dev/null
serverup
done=no
for _ in $(seq 1 60); do
	curl -s -b "$J" "$U$JOB" | grep -q '<span class="label [a-z]*">done</span>' && { done=yes; break; }
	sleep 1
done
check "with the server back, the result arrives by itself" "$done" yes
reported=no
for _ in $(seq 1 100); do
	[ "$(grep -c 'Reported' "$DIR/agent.log")" -ge 2 ] && { reported=yes; break; }
	sleep 1
done
check "and so does the report, within two minutes" "$reported" yes
sleep 5
pb_stored "$DIR/agent.backup"
check "the result is recorded once" "$(grep -c '^{"event":.*Job \\"Slow and once\\" finished: done' "$DIR/agent.backup")" 1
check "there is one run of the job, and it is done" "$(grep -c '^{"run":.*"job_title":"Slow and once"' "$DIR/agent.backup")$(grep -c '^{"run":.*"job_title":"Slow and once".*"state":"done"' "$DIR/agent.backup")" 11
check "what the job did was done once" "$(wc -l <"$DIR/ran" | tr -d ' ')" 1
check "the report made after the job arrived once" "$(grep -c 'Reported' "$DIR/agent.log")" 2
check "the agent gave up on nothing" "$(grep -c 'given up on' "$DIR/agent.log")" 0
check "and keeps no result on disk once the portal has it" "$([ -e "$DIR/agent.json.undelivered" ] && echo kept)" ""

echo "2b. the agent is restarted while it keeps a result"
JOB=$(curl -s -b "$J" -o /dev/null -D - -d "csrf=$CSRF" -d 'title=Kept across a restart' -d "device=$DEV" -d mode=none -d "pre_script=$SCRIPT" -d when=now -d reboot=never "$U/jobs" | tr -d '\r' | sed -n 's/^Location: //p')
for _ in $(seq 1 60); do
	grep -q 'Starting job .*Kept across a restart' "$DIR/agent.log" && break
	sleep 0.5
done
check "the agent takes a second job" "$(grep -c 'Starting job .*Kept across a restart' "$DIR/agent.log")" 1
docker stop "$NAME" >/dev/null
for _ in $(seq 1 180); do # a scan comes first, as above
	grep -q 'Result not delivered; it will be sent again.*job="Kept across a restart"' "$DIR/agent.log" && break
	sleep 1
done
check "its result is written down beside its identity, for its owner alone" "$(stat -c %a "$DIR/agent.json.undelivered" 2>&1)$(grep -c 'Kept across a restart' "$DIR/agent.json.undelivered" 2>/dev/null)" 6001
kill "$AGENT" 2>/dev/null
wait "$AGENT" 2>/dev/null
"$PB" agent --state "$DIR/agent.json" --poll 2 --interval 3600 --allow-scripts --no-inside >"$DIR/agent2.log" 2>&1 &
AGENT=$!
PIDS="$PIDS $AGENT"
for _ in $(seq 1 30); do
	grep -q 'kept from before this start' "$DIR/agent2.log" && break
	sleep 0.5
done
check "the agent, started again, says it has one result to send" "$(grep -c '1 result(s) kept from before this start will be sent to the portal' "$DIR/agent2.log")" 1
docker start "$NAME" >/dev/null
serverup
done=no
for _ in $(seq 1 90); do
	curl -s -b "$J" "$U$JOB" | grep -q '<span class="label [a-z]*">done</span>' && { done=yes; break; }
	sleep 1
done
check "with the server back, the result of the job done before the restart arrives" "$done" yes
check "what the job did was done once, and not again by the new agent" "$(wc -l <"$DIR/ran" | tr -d ' ')" 2
gone=no
for _ in $(seq 1 20); do
	[ -e "$DIR/agent.json.undelivered" ] || { gone=yes; break; }
	sleep 0.5
done
check "and the file is taken away" "$gone" yes

echo "2c. the agent is killed in the middle of a job"
JOB=$(curl -s -b "$J" -o /dev/null -D - -d "csrf=$CSRF" -d 'title=Cut short' -d "device=$DEV" -d mode=none -d "pre_script=$SCRIPT" -d when=now -d reboot=never "$U/jobs" | tr -d '\r' | sed -n 's/^Location: //p')
for _ in $(seq 1 360); do # an agent takes work after its first scan
	grep -q 'Starting job .*Cut short' "$DIR/agent2.log" && break
	sleep 0.5
done
check "the agent takes a third job, and writes down that it has" "$(grep -c 'Starting job .*Cut short' "$DIR/agent2.log")$(grep -c 'Cut short' "$DIR/agent.json.working" 2>/dev/null)" 11
kill -9 "$AGENT" 2>/dev/null
wait "$AGENT" 2>/dev/null
check "the portal still shows the run as under way" "$(curl -s -b "$J" "$U$JOB" | grep -c '<span class="label [a-z]*">running</span>')" 1
"$PB" agent --state "$DIR/agent.json" --poll 2 --interval 3600 --allow-scripts --no-inside >"$DIR/agent3.log" 2>&1 &
AGENT=$!
PIDS="$PIDS $AGENT"
failed=no
for _ in $(seq 1 60); do
	curl -s -b "$J" "$U$JOB" | grep -q '<span class="label [a-z]*">failed</span>' && { failed=yes; break; }
	sleep 1
done
check "started again, the agent tells the portal, which shows the run as failed within a minute" "$failed" yes
check "and why" "$(curl -s -b "$J" "$U$JOB" | grep -c 'The agent stopped while it was doing this job')" 1
check "the agent says so in its log" "$(grep -c '1 job(s) had been taken and not finished when this agent last stopped' "$DIR/agent3.log")" 1
check "and keeps no note of it afterward" "$([ -e "$DIR/agent.json.working" ] && echo kept)" ""

echo "2d. the agent is killed in the scan that follows a job, as by the restart the job asked for"
JOB=$(curl -s -b "$J" -o /dev/null -D - -d "csrf=$CSRF" -d 'title=Done and cut' -d "device=$DEV" -d mode=none -d "pre_script=$SCRIPT" -d when=now -d reboot=never "$U/jobs" | tr -d '\r' | sed -n 's/^Location: //p')
for _ in $(seq 1 1800); do
	grep -q 'Step finished.*Done and cut' "$DIR/agent3.log" && break
	sleep 0.1
done
kill -9 "$AGENT" 2>/dev/null
wait "$AGENT" 2>/dev/null
check "the job's step had ended, and its result was not sent" "$(grep -c 'Step finished.*Done and cut.*status=ok' "$DIR/agent3.log")$(grep -c 'Done and cut.* finished: ' "$DIR/agent3.log")" 10
"$PB" agent --state "$DIR/agent.json" --poll 2 --interval 3600 --allow-scripts --no-inside >"$DIR/agent4.log" 2>&1 &
AGENT=$!
PIDS="$PIDS $AGENT"
ended=""
for _ in $(seq 1 180); do
	ended=$(curl -s -b "$J" "$U$JOB" | sed -n 's/.*<span class="label [a-z]*">\(done\|failed\)<\/span>.*/\1/p' | head -1)
	[ -n "$ended" ] && break
	sleep 1
done
check "started again, the agent sends the result it had written down, and the run is shown as done" "$ended" "done"
check "and nothing says that a job was cut short" "$(grep -c 'had been taken and not finished' "$DIR/agent4.log")" 0
kill "$AGENT" 2>/dev/null
stop "$AP"

echo "3. the server is stopped and started under load"
outage stopped "docker stop $NAME >/dev/null" "docker start $NAME >/dev/null; serverup" 6 $((PORT + 3))

echo "4. packets to the server are dropped for a minute"
if sudo -n true 2>/dev/null && command -v iptables >/dev/null 2>&1 || sudo -n iptables -S OUTPUT >/dev/null 2>&1; then
	outage cut "sudo -n iptables -I OUTPUT -p tcp -d 127.0.0.1 --dport $DBPORT -j DROP && cut=yes" "uncut" 60 $((PORT + 4))
	check "the rule that dropped them is gone" "$(sudo -n iptables -S OUTPUT | grep -c -- "--dport $DBPORT ")" 0
else
	echo "  not run  dropping packets: this user cannot run iptables with sudo here"
fi

echo "5. the server's disk is full for half a minute"
if [ -n "$DISK" ]; then
	# Filled from outside the container: what is written to a disk kept in
	# memory counts against the writer's memory limit, and from inside it
	# is the server that the kernel then kills.
	outage full "sudo -n dd if=/dev/zero of=$DIR/disk/fill bs=1M 2>/dev/null; true" "sudo -n rm -f $DIR/disk/fill; serverup" 30 $((PORT + 6)) reads
	echo "  the server, meanwhile: $(docker logs "$NAME" 2>&1 | grep -c -i 'no space left on device') line(s) of no space left, $(docker logs "$NAME" 2>&1 | grep -c 'PANIC') of panic"
else
	echo "  not run  a full disk: this user cannot mount a disk of a fixed size with sudo here"
fi

echo "6. the server stands still for seven seconds"
# A server that is slow for a moment, as one is while it writes a large
# checkpoint to a busy disk, is not a server that is gone: the portal waits
# for it, and does not read everything back from it, which on a large fleet
# is minutes of answering nothing.
pb_database
U=http://127.0.0.1:$((PORT + 7))
if start $((PORT + 7)) still; then
	P=$PID
	J=$DIR/still.jar
	signin "$U" still "$J"
	check "a change is taken before" "$(code -b "$J" -d "csrf=$CSRF" -d name=before-still -d kind=manual "$U/tags")" 303
	# Twice, so that one of them falls where the portal says to the server
	# that it is still its writer, which it does every ten seconds.
	for _ in 1 2; do
		docker pause "$NAME" >/dev/null
		sleep 7
		docker unpause "$NAME" >/dev/null
		sleep 6
	done
	check "a change is taken after, by the same portal" "$(code -b "$J" -d "csrf=$CSRF" -d name=after-still -d kind=manual "$U/tags")$(kill -0 "$P" 2>/dev/null && echo running)" 303running
	check "which never took the server for gone" "$(grep -c 'The database does not answer\|A change could not be saved' "$DIR/still.out")" 0
	check "and read nothing back from it" "$(grep -c 'msg="The database answers again' "$DIR/still.out")" 0
	stop "$P"
else
	check "a portal starts" no yes
fi

echo "7. the server stands still for twelve seconds while a change is being saved"
# The same slow moment, but with a change under way in it. Whatever the
# portal makes of that, it has to say so in words within the time a person
# or an agent waits, what it said has to be so, and it has to carry on by
# itself.
pb_database
U=http://127.0.0.1:$((PORT + 8))
if start $((PORT + 8)) during; then
	P=$PID
	J=$DIR/during.jar
	signin "$U" during "$J"
	check "a change is taken before" "$(code -b "$J" -d "csrf=$CSRF" -d name=before-during -d kind=manual "$U/tags")" 303
	docker pause "$NAME" >/dev/null
	T0=$(date +%s)
	curl -s -o "$DIR/during.body" -w '%{http_code}' --max-time 60 -b "$J" -d "csrf=$CSRF" -d name=in-the-stall -d kind=manual "$U/tags" >"$DIR/during.code" &
	ASK=$!
	sleep 12
	docker unpause "$NAME" >/dev/null
	wait "$ASK"
	TOOK=$(($(date +%s) - T0))
	ANSWER=$(cat "$DIR/during.code")
	echo "  the change was answered $ANSWER after $TOOK seconds"
	atleast "the change was answered, one way or the other" "$(case "$ANSWER" in 303 | 503) echo 1 ;; *) echo 0 ;; esac)" 1
	atleast "within the time an agent waits for an answer" "$((30 - TOOK))" 0
	# The portal carries on by itself: how long until it takes a change again.
	BACK=""
	for n in $(seq 1 120); do
		if [ "$(code -b "$J" -d "csrf=$CSRF" -d name=after-during -d kind=manual "$U/tags")" = 303 ]; then
			BACK=$(($(date +%s) - T0 - 12))
			break
		fi
		sleep 1
	done
	echo "  it took a change again ${BACK:-never} seconds after the server went on"
	check "the portal carries on by itself, and is the same portal" "$([ -n "$BACK" ] && kill -0 "$P" 2>/dev/null && echo running)" running
	HAS=$(curl -s -b "$J" "$U/tags" | grep -c '>in-the-stall<')
	case "$ANSWER" in
	303) check "a change that was answered as taken is there" "$HAS" 1 ;;
	*)
		if grep -q 'cannot tell whether it was' "$DIR/during.body"; then
			echo "  ok    the answer says the portal cannot tell whether it was saved (it is there: $HAS)"
		else
			check "a change that was answered as not saved is not there" "$HAS" 0
			check "and the answer says so in words" "$(grep -c 'this was not saved' "$DIR/during.body")" 1
		fi
		;;
	esac
	# A change that was refused whole, by a server that then holds exactly
	# what it held, costs a new connection and no reading back: on a large
	# fleet reading back is minutes of answering nothing.
	echo "  the portal, meanwhile: $(grep -c 'msg="A change could not be saved' "$DIR/during.out") change(s) not saved, carried on $(grep -c 'msg="The database answers again, and holds exactly what it held' "$DIR/during.out") time(s) without reading back and $(grep -c 'msg="The database answers again and everything has been read back from it' "$DIR/during.out") time(s) after reading everything back"
	if [ "$ANSWER" = 503 ] && grep -q 'this was not saved' "$DIR/during.body"; then
		check "the portal said once that a change could not be saved" "$(grep -c 'msg="A change could not be saved' "$DIR/during.out")" 1
		check "and carried on without reading everything back" "$(grep -c 'msg="The database answers again, and holds exactly what it held' "$DIR/during.out")$(grep -c 'everything has been read back from it' "$DIR/during.out")" 10
	fi
	stop "$P"
else
	check "a portal starts" no yes
fi

[ "$fails" -eq 0 ] && echo "all passed" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
