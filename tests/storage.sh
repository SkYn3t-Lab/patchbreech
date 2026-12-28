#!/bin/sh
# End-to-end test of where the portal keeps its state: a PostgreSQL database.
#
#   sh tests/storage.sh /path/to/patchbreech
#
# Starts portals on loopback ports, each with a throwaway data directory and
# a database of its own (tests/database.sh says what that needs), and proves:
#
#   1. a portal that has no database, or cannot reach it, says so and stops;
#      the database's address is in no log and, given in a file, in no
#      command line
#   2. a second portal on the same database is refused
#   3. a data directory of a portal that kept files, tests/kept-as-files,
#      made by version 0.33's own tools/demo.sh, is moved into the database
#      on the first start, and the files are kept under other names
#   4. a database that a newer program has used is refused untouched
#   5. the database goes away while devices report and an operator works:
#      changes are refused in words, pages are still served, the portal
#      carries on by itself when the database returns, and nothing that was
#      answered is lost
#   6. a backup restored into an empty database gives the same pages
#   7. two hundred devices report at once
#   8. a portal that is killed outright can be started again a minute later,
#      with everything it had answered
#   9. a portal that was frozen for longer than a minute, and replaced
#      meanwhile, writes nothing when it wakes, and stops
#  10. a lost administrator token is replaced from the command line, only
#      while the portal is stopped, and the old one and its sessions end
#
# It takes about seven minutes, three of them waiting in steps 8 and 9.
set -u
PB=${1:?usage: storage.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
HERE=$(cd "$(dirname "$0")" && pwd)
PORT=${STORAGE_TEST_PORT:-18560}
DIR=$(mktemp -d)
PIDS=""
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
atleast() { # description, actual, least
	if [ "$2" -ge "$3" ] 2>/dev/null; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want at least $3"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
finish() {
	touch "$DIR/stop"
	for pid in $PIDS; do kill "$pid" 2>/dev/null; done
	wait 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
trap finish EXIT
[ -d "$HERE/kept-as-files" ] || { echo "CANNOT RUN: the data directory this test moves into a database, tests/kept-as-files, is not beside this script"; exit 3; }

# start port name [portal flags]: a portal on a port with the data directory
# $DIR/name; its process is left in PID. It waits until the portal answers
# or has stopped.
start() {
	port=$1 name=$2
	shift 2
	# Nothing is fetched from the internet: the pages of two portals are
	# compared, and one that still waits for a download would differ.
	"$PB" portal --listen 127.0.0.1:$port --data "$DIR/$name" --epss-scores none --exploited-list none "$@" >>"$DIR/$name.out" 2>&1 &
	PID=$!
	PIDS="$PIDS $PID"
	for _ in $(seq 1 100); do
		[ "$(code http://127.0.0.1:$port/login)" = 200 ] && return 0
		kill -0 "$PID" 2>/dev/null || return 1
		sleep 0.2
	done
	return 1
}
stop() { # pid
	kill "$1" 2>/dev/null
	wait "$1" 2>/dev/null
}
# signin url name jar: with the administrator token of the data directory
# $DIR/name; leaves the form token in CSRF.
signin() {
	curl -s -o /dev/null -c "$3" --data-urlencode "token@$DIR/$2/admin-token" "$1/login"
	CSRF=$(curl -s -b "$3" "$1/add" | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
}
join() { # url jar hostname -> "id.secret"
	token=$(curl -s -b "$2" -d "csrf=$CSRF" "$1/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
	curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$token\",\"hostname\":\"$3\"}" "$1/api/v1/enroll" |
		sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'
}
PASSWORD=$(echo "$PATCHBREECH_DATABASE" | sed 's|^[a-z]*://[^:]*:\([^@]*\)@.*|\1|')

echo "1. a portal needs its database"
(
	unset PATCHBREECH_DATABASE
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/none" >"$DIR/none.out" 2>&1
	echo $? >"$DIR/none.status"
)
check "without one it stops" "$(cat "$DIR/none.status")" 1
check "and says how to give it one" "$(grep -c 'level=fatal msg="The portal did not start: the portal keeps everything in a PostgreSQL database and was not told where it is. Give its address, .*, in a file named with --database-file or with the variable PATCHBREECH_DATABASE_FILE"' "$DIR/none.out")" 1
check "in one line" "$(wc -l <"$DIR/none.out" | tr -d ' ')" 1
began=$(date +%s)
PATCHBREECH_DATABASE='postgres://nobody:not-a-real-password@127.0.0.1:1/nothing?sslmode=disable' "$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/none" >"$DIR/unreachable.out" 2>&1
check "with one that does not answer it stops" "$?" 1
check "at once" "$([ $(($(date +%s) - began)) -lt 20 ] && echo yes)" yes
check "saying that it cannot be reached" "$(grep -c 'level=fatal msg="The portal did not start, because its database cannot be used: ' "$DIR/unreachable.out")" 1
check "and never its address" "$(grep -c 'not-a-real-password' "$DIR/unreachable.out")" 0
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/none" --database-file "$DIR/no-such-file" >"$DIR/nofile.out" 2>&1
check "a file for the address that is not there stops it too" "$?$(grep -c 'level=fatal .*the file that holds the database.s address cannot be read' "$DIR/nofile.out")" 11
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/none" --database "$PATCHBREECH_DATABASE" >"$DIR/both.out" 2>&1
check "an address with its password, typed into the command, stops it, and the message says where to put it" "$?$(grep -c "level=fatal .*the database's address, which has its password in it, was typed into the command with --database.*name the file with --database-file" "$DIR/both.out")" 11
check "neither message repeats the address" "$(cat "$DIR/nofile.out" "$DIR/both.out" | grep -c "$PASSWORD")" 0
(
	umask 077
	echo "$PATCHBREECH_DATABASE" >"$DIR/address"
)
ADDRESS=$PATCHBREECH_DATABASE
unset PATCHBREECH_DATABASE
start $PORT one --database-file "$DIR/address"
check "the address may be given in a file" "$?" 0
ONE=$PID
check "then the password is in no command line" "$(ps -o args= -p "$ONE" | grep -c "$PASSWORD")" 0
check "nor in what the portal writes out" "$(grep -c "$PASSWORD" "$DIR/one.out")$(grep -r -c "$PASSWORD" "$DIR/one/logs" | grep -v ':0' | wc -l | tr -d ' ')" 00
check "which says where its state is kept" "$(grep -c 'msg="The portal keeps its state in PostgreSQL" host="\{0,1\}127.0.0.1:[0-9]* ' "$DIR/one.out")" 1
check "a help text shows no address either" "$(PATCHBREECH_DATABASE=$ADDRESS "$PB" portal --help 2>&1 | grep -c "$PASSWORD")" 0
export PATCHBREECH_DATABASE=$ADDRESS

echo "2. one portal to a database"
began=$(date +%s)
"$PB" portal --listen 127.0.0.1:$((PORT + 1)) --data "$DIR/second" >"$DIR/second.out" 2>&1
check "a second portal on the same database stops" "$?" 1
check "saying that another one is using it" "$(grep -c 'level=fatal .*another patchbreech portal is using this database' "$DIR/second.out")" 1
check "as soon as the first is heard from again, not after the full wait" "$([ $(($(date +%s) - began)) -lt 45 ] && echo yes)" yes
check "the first portal is untouched" "$(code http://127.0.0.1:$PORT/login)" 200
stop "$ONE"
start $PORT one
check "when the first has stopped, the next starts without waiting" "$?$(grep -c 'Waiting to see whether it has stopped' "$DIR/one.out")" 00
stop "$PID"

echo "3. a portal that kept files moves into the database"
pb_database
MOVEDDB=$PATCHBREECH_DATABASE
cp -r "$HERE/kept-as-files" "$DIR/moved"
chmod -R go-rwx "$DIR/moved"
U=http://127.0.0.1:$((PORT + 2))
start $((PORT + 2)) moved
check "it starts" "$?" 0
MOVED=$PID
line=$(grep 'msg="Moved this portal.s files into the database' "$DIR/moved.out")
check "and says that it moved them" "$(echo "$line" | grep -c 'devices=6 ')" 1
check "every run" "$(echo "$line" | sed -n 's/.* runs=\([0-9]*\) .*/\1/p')" "$(ls "$HERE/kept-as-files/tasks" | wc -l | tr -d ' ')"
check "every job" "$(echo "$line" | sed -n 's/.* jobs=\([0-9]*\) .*/\1/p')" "$(ls "$HERE/kept-as-files/jobs" | wc -l | tr -d ' ')"
check "every line of the activity record" "$(echo "$line" | sed -n 's/.* activity_lines=\([0-9]*\) .*/\1/p')" "$(wc -l <"$HERE/kept-as-files/activity.jsonl" | tr -d ' ')"
check "the files are kept, under names that say they are done with" "$(ls "$DIR/moved" | grep -c '\.moved-to-the-database$')" "$(ls "$HERE/kept-as-files" | wc -l | tr -d ' ')"
check "and none under its old name" "$(ls "$DIR/moved" | grep -v -e '\.moved-to-the-database$' -e '^logs$' | wc -l | tr -d ' ')" 0
MJ=$DIR/morgan
check "an account signs in with the password it had" "$(code -c "$MJ" -d name=morgan -d token=demo-password-123 $U/login)" 303
page=$(curl -s -b "$MJ" $U/)
check "the devices are there" "$(echo "$page" | grep -c -E '>(web-01|db-01|build-win|attic-nas|bsd-gw|dev-arch)</a>')" 6
check "the overview counts them" "$(curl -s -b "$MJ" $U/dashboard | grep -c '<strong>6</strong><span>devices</span>')" 1
pb_stored "$DIR/moved.backup"
for file in "$HERE"/kept-as-files/software/*.json; do
	id=$(basename "$file" .json)
	want=$(python3 -I -c 'import json,sys; print(len(json.load(open(sys.argv[1]))))' "$file")
	got=$(grep "^{\"software\":{\"device\":\"$id\"" "$DIR/moved.backup" | python3 -I -c 'import json,sys; print(len(json.loads(sys.stdin.read() or "{\"software\":{\"packages\":[]}}")["software"]["packages"]))')
	check "the software of $id, package for package" "$got" "$want"
done
check "the scripts, as they were written" "$(grep -c '^{"script":{.*"name":"drain-node","shell":"sh","body":"echo \\"taking this machine out of the pool\\""' "$DIR/moved.backup")" 1
check "the accounts" "$(grep -c '^{"account":{"name":"' "$DIR/moved.backup")" 3
want=$(python3 -I -c 'import json,sys; print(len({(p["kind"], p["name"]) for f in sys.argv[1:] for p in json.load(open(f))}))' "$HERE"/kept-as-files/software/*.json)
check "the software page counts every package the devices have" "$(curl -s -b "$MJ" $U/inventory/software | sed -n 's/.*<h1>Software<\/h1><span class="count">\([0-9]*\)<.*/\1/p')" "$want"
stop "$MOVED"
start $((PORT + 2)) moved
MOVED=$PID
check "a second start moves nothing again" "$?$(grep -c 'Moved this portal.s files' "$DIR/moved.out")" 01
check "and the session is still good" "$(code -b "$MJ" $U/)" 200
mkdir "$DIR/both" && cp -r "$HERE/kept-as-files/." "$DIR/both/" && chmod -R go-rwx "$DIR/both"
stop "$MOVED"
start $((PORT + 2)) both
MOVED=$PID
check "files beside a database that holds a portal are left alone, and it says so" "$?$(grep -c 'level=warn msg="This data directory still holds a portal.s state as files' "$DIR/both.out")$([ -s "$DIR/both/portal.json" ] && echo kept)" 01kept
check "the count of devices for each version of each package, made by the move, agrees with a fresh count" "$("$PB" portal test-database software "$PATCHBREECH_DATABASE" 2>&1 | cut -d' ' -f1)" agrees

echo "4. a database from a newer program"
pb_database
start $((PORT + 3)) newer
check "a portal starts on an empty database" "$?" 0
stop "$PID"
"$PB" portal test-database newer "$PATCHBREECH_DATABASE"
"$PB" portal --listen 127.0.0.1:$((PORT + 3)) --data "$DIR/newer" >"$DIR/newer2.out" 2>&1
check "once a newer program has used it, this one stops" "$?" 1
check "saying which version it needs" "$(grep -c 'level=fatal .*this database was last used by a newer patchbreech: it is at schema step [0-9][0-9]* and this program knows [0-9][0-9]*. Start that version, or a newer one. Nothing was changed' "$DIR/newer2.out")" 1
"$PB" portal backup "$DIR/newer.backup" >"$DIR/newer.backup.out" 2>&1
check "nor does it back it up" "$?$(grep -c 'back it up with that version' "$DIR/newer.backup.out")$([ -e "$DIR/newer.backup" ] && echo file)" 11

echo "5. the database goes away under load, and comes back"
pb_database
AWAY=$PATCHBREECH_DATABASE
U=http://127.0.0.1:$((PORT + 4))
start $((PORT + 4)) load
LOAD=$PID
J=$DIR/load.jar
signin $U load "$J"
for n in 1 2 3 4; do eval "D$n=\$(join $U $J load-$n)"; done
reporter() { # number, id.secret: reports in a row, each numbered
	i=0
	while [ ! -e "$DIR/stop" ] && [ ! -e "$DIR/stop5" ]; do
		i=$((i + 1))
		c=$(code -H "Authorization: Bearer $2" -H 'Content-Type: application/json' -d "{\"hostname\":\"load-$1\",\"os\":\"linux\",\"arch\":\"amd64\",\"agent\":\"n$i\",\"providers\":[\"apt\"],\"updates\":[{\"provider\":\"apt\",\"name\":\"marker\",\"current\":\"$i\",\"target\":\"$((i + 1))\"}]}" $U/api/v1/report)
		echo "$i $c" >>"$DIR/reports.$1"
	done
}
operator() { # makes tags in a row, each numbered
	i=0
	while [ ! -e "$DIR/stop" ] && [ ! -e "$DIR/stop5" ]; do
		i=$((i + 1))
		c=$(curl -s -o "$DIR/tag.answer" -w '%{http_code}' -b "$J" -d "csrf=$CSRF" -d "name=made-$i" -d kind=manual $U/tags)
		# One change can be caught at the very moment it is committed: the
		# portal then says it cannot tell whether it was saved, which is
		# the truth, and that one is counted apart.
		if [ "$c" = 503 ] && grep -q 'cannot tell whether it was' "$DIR/tag.answer"; then
			echo "$i $c" >>"$DIR/tags.doubt"
		else
			echo "$i $c" >>"$DIR/tags.log"
		fi
	done
}
LOOPS=""
for n in 1 2 3 4; do
	eval "reporter $n \"\$D$n\" &"
	LOOPS="$LOOPS $!"
done
operator &
LOOPS="$LOOPS $!"
sleep 3
"$PB" portal test-database away "$AWAY"
sleep 6
check "a report that arrives meanwhile is told to come again" "$(curl -s -D - -o "$DIR/refused" -H "Authorization: Bearer $D1" -H 'Content-Type: application/json' -d '{"hostname":"load-1","agent":"meanwhile"}' $U/api/v1/report | tr -d '\r' | grep -c -E '^HTTP/1.1 503|^Retry-After: 5')" 2
check "in words that say what happened and what to do" "$(grep -c '^The portal cannot save to its database, so nothing can be changed at the moment and this was not saved. Nothing that was done before is lost. The portal carries on by itself as soon as the database answers again' "$DIR/refused")" 1
check "an agent asking for work is told the same" "$(code -H "Authorization: Bearer $D1" -H 'Content-Type: application/json' -d '{"caps":{}}' $U/api/v1/poll)" 503
check "a change by a person is refused the same way" "$(code -b "$J" -d "csrf=$CSRF" -d name=meanwhile -d kind=manual $U/tags)" 503
check "nobody can sign in, and is told why" "$(curl -s --data-urlencode "token@$DIR/load/admin-token" $U/login | grep -c 'The portal cannot save to its database')" 1
check "pages are still served" "$(code -b "$J" $U/)$(code -b "$J" $U/dashboard)$(code -b "$J" $U/tags)" 200200200
check "with what the portal held" "$(curl -s -b "$J" $U/ | grep -c -E '>load-[1-4]</a>')" 4
curl -s -b "$J" $U/tags | grep -o '>made-[0-9]*<' | tr -d '<>' | sort -u >"$DIR/shown"
curl -s -b "$J" $U/activity | grep -o 'Made tag made-[0-9]*' | sed 's/.* //' | sort -u >>"$DIR/shown"
check "the log says the database does not answer" "$(grep -c -E 'level=error msg="(A change could not be saved|The database does not answer)' "$DIR/load.out")" 1
"$PB" portal test-database back "$AWAY"
back=no
for _ in $(seq 1 60); do
	if [ "$(code -b "$J" -d "csrf=$CSRF" -d name=back-again -d kind=manual $U/tags)" = 303 ]; then
		back=yes
		break
	fi
	sleep 0.5
done
check "when the database returns, changes are taken again" "$back" yes
sleep 3
touch "$DIR/stop5"
wait $LOOPS
check "by the same portal, which was never restarted" "$(kill -0 "$LOAD" 2>/dev/null && echo running)$(grep -c 'portal listening on' "$DIR/load.out")" running1
check "which says so in its log" "$(grep -c 'level=info msg="The database answers again' "$DIR/load.out")" 1
pb_stored "$DIR/load.backup"
lost=0
for n in 1 2 3 4; do
	atleast "device $n was answered before the database went" "$(awk '$2 == 200' "$DIR/reports.$n" | head -1 | wc -l)" 1
	atleast "device $n was refused while it was away" "$(grep -c ' 503$' "$DIR/reports.$n")" 1
	check "device $n was never answered anything else" "$(grep -c -v -E ' (200|503)$' "$DIR/reports.$n")" 0
	check "device $n is answered again at the end" "$(tail -1 "$DIR/reports.$n" | cut -d' ' -f2)" 200
	last=$(awk '$2 == 200 { n = $1 } END { print n }' "$DIR/reports.$n")
	check "the last report device $n was answered is the one that is kept" "$(grep -c "^{\"device\":{.*\"name\":\"load-$n\".*\"agent\":\"n$last\"" "$DIR/load.backup")" 1
done
atleast "the operator's work was refused while the database was away" "$(grep -c ' 503$' "$DIR/tags.log")" 1
check "and never answered anything but yes or that" "$(grep -c -v -E ' (303|503)$' "$DIR/tags.log")" 0
for i in $(awk '$2 == 303 { print $1 }' "$DIR/tags.log"); do
	grep -q "^{\"tag\":{\"name\":\"made-$i\"" "$DIR/load.backup" || lost=$((lost + 1))
done
atleast "the operator made tags before and after" "$(grep -c ' 303$' "$DIR/tags.log")" 2
check "every tag the operator was told is made, is kept" "$lost" 0
kept=0
for i in $(awk '$2 == 503 { print $1 }' "$DIR/tags.log"); do
	grep -q "^{\"tag\":{\"name\":\"made-$i\"" "$DIR/load.backup" && kept=$((kept + 1))
done
check "and none that was refused as not saved is there" "$kept" 0
check "at most the one change caught mid-commit was answered as in doubt" "$([ "$(cat "$DIR/tags.doubt" 2>/dev/null | wc -l)" -le 1 ] && echo yes)" yes
unstored=0
for name in $(sort -u "$DIR/shown"); do
	grep -q "^{\"tag\":{\"name\":\"$name\"" "$DIR/load.backup" || unstored=$((unstored + 1))
done
atleast "pages showed tags while the database was away" "$(sort -u "$DIR/shown" | wc -l)" 1
check "and none that is not stored" "$unstored" 0
check "nor the change made meanwhile" "$(grep -c '"name":"meanwhile"' "$DIR/load.backup")$(curl -s -b "$J" $U/tags | grep -c '>meanwhile<')" 00
stop "$LOAD"

echo "6. a backup, restored into an empty database, gives the same pages"
export PATCHBREECH_DATABASE=$MOVEDDB # the portal that moved in from files
U=http://127.0.0.1:$((PORT + 2))
JOB=$(curl -s -b "$MJ" $U/jobs | sed -n 's/.*href="\(\/jobs\/[0-9a-f]*\)".*/\1/p' | head -1)
DEV=$(curl -s -b "$MJ" $U/ | sed -n 's/.*href="\(\/devices\/[0-9a-f]*\)">web-01<.*/\1/p' | head -1)
PAGES="/ /dashboard /patches /jobs $JOB /policies /scripts /tags /activity /inventory /inventory/software /vulnerabilities /accounts /settings /account $DEV /patches.csv /inventory.csv /inventory/software.csv /vulnerabilities.csv"
# What a page says about time passing is leveled, because the two portals
# are looked at some seconds apart.
level() { sed -E 's/just now|[0-9]+ (second|minute|hour|day)s? ago/A WHILE AGO/g; s/in [0-9]+ (second|minute|hour|day)s?/IN A WHILE/g'; }
fetch() { # folder
	mkdir -p "$1"
	n=0
	for p in $PAGES; do
		n=$((n + 1))
		curl -s -b "$MJ" "$U$p" | level >"$1/$n"
	done
}
sleep 1 # the portal's first look at what is due has been taken
check "there is a job and a device to look at" "$([ -n "$JOB" ] && [ -n "$DEV" ] && echo yes)" yes
fetch "$DIR/before"
check "the pages have something on them" "$(grep -l -E '<h1>|^device,|^vulnerability,' "$DIR"/before/* | wc -l | tr -d ' ')" "$(echo $PAGES | wc -w | tr -d ' ')"
out=$("$PB" portal backup "$DIR/whole.backup" 2>&1)
check "a backup is made while the portal runs" "$?$(echo "$out" | grep -c '^Backed up to .*: 6 devices, ')" 01
check "it is private" "$(stat -c %a "$DIR/whole.backup")" 600
check "it is one JSON value to a line, from its head to its end" "$(python3 -I -c '
import json, sys
lines = [json.loads(l) for l in open(sys.argv[1])]
print(lines[0]["patchbreech_backup"], len(lines) - 2 == lines[-1]["end"]["lines"], sorted({k for l in lines[1:] for k in l}) )' "$DIR/whole.backup")" "1 True ['account', 'device', 'end', 'event', 'fixes', 'job', 'number', 'portal', 'run', 'script', 'session', 'software', 'tag']"
"$PB" portal backup "$DIR/whole.backup" >"$DIR/again.out" 2>&1
check "a backup never writes over a file" "$?$(grep -c 'is already there' "$DIR/again.out")" 11
"$PB" portal restore "$DIR/whole.backup" >"$DIR/full.out" 2>&1
check "it is not restored into a database a portal is running on" "$?$(grep -c 'nothing was restored: another patchbreech portal is using this database' "$DIR/full.out")" 11
head -c 2000 "$DIR/whole.backup" >"$DIR/cut.backup"
stop "$MOVED"
"$PB" portal restore "$DIR/whole.backup" >"$DIR/full.out" 2>&1
check "nor, with that portal stopped, into a database that holds one" "$?$(grep -c 'nothing was restored, and the database is as it was: the database already holds a portal' "$DIR/full.out")" 11
pb_database
"$PB" portal restore "$DIR/cut.backup" >"$DIR/cut.out" 2>&1
check "a backup that was cut short is not restored" "$?$(grep -c -E 'nothing was restored: .*(damaged|cut short)' "$DIR/cut.out")" 11
out=$("$PB" portal restore "$DIR/whole.backup" 2>&1)
check "the whole one is restored into an empty database" "$?$(echo "$out" | grep -c '^Restored from .*: 6 devices, ')" 01
tail -n +2 "$DIR/whole.backup" >"$DIR/whole.tail"
"$PB" portal backup "$DIR/second.backup" >/dev/null 2>&1
check "a backup of what was restored is the first backup again, line for line" "$(tail -n +2 "$DIR/second.backup" | cmp -s - "$DIR/whole.tail" && echo same)" same
start $((PORT + 2)) restored
check "a portal starts on it, with a data directory that is new" "$?" 0
RESTORED=$PID
fetch "$DIR/after"
same=0
n=0
for p in $PAGES; do
	n=$((n + 1))
	if cmp -s "$DIR/before/$n" "$DIR/after/$n"; then same=$((same + 1)); else echo "        $p differs:"; diff "$DIR/before/$n" "$DIR/after/$n" | head -40 | cut -c1-240; fi
done
check "every page is the same, byte for byte, for the browser that was signed in" "$same" "$(echo $PAGES | wc -w | tr -d ' ')"
check "after a restore the count agrees with a fresh count" "$("$PB" portal test-database software "$PATCHBREECH_DATABASE" 2>&1 | cut -d' ' -f1)" agrees
stop "$RESTORED"

echo "7. two hundred devices report at once"
pb_database
U=http://127.0.0.1:$((PORT + 5))
start $((PORT + 5)) many
MANY=$PID
J=$DIR/many.jar
signin $U many "$J"
mkdir "$DIR/bodies"
n=0
while [ $n -lt 200 ]; do
	n=$((n + 1))
	echo "$(join $U "$J" many-$n)" >"$DIR/bodies/$n.who"
done
check "two hundred devices are enrolled" "$(cat "$DIR"/bodies/*.who | grep -c -E '^[0-9a-f]{12}\.[0-9a-f]{64}$')" 200
python3 -I - "$DIR/bodies" <<'EOF'
import json, sys
for n in range(1, 201):
    report = {
        "hostname": "many-%d" % n, "os": "linux", "arch": "amd64", "agent": "0.34.0", "interval": 3600, "providers": ["apt"],
        "updates": [{"provider": "apt", "name": "package-%03d" % i, "current": "1.%d" % n, "target": "2.%d" % n, "security": i % 7 == 0,
                     "cves": ["CVE-2026-%04d" % i] if i % 7 == 0 else []} for i in range(300)],
        "asset": {"maker": "Made Up", "model": "M%d" % n, "serial": "S%05d" % n, "system": "Ubuntu 24.04.4 LTS", "system_id": "ubuntu", "version": "24.04",
                  "cores": 4, "memory_mb": 8192, "disks": [{"name": "sda", "gb": 100}], "nets": [{"name": "eth0", "mac": "02:00:00:00:%02x:%02x" % (n // 256, n % 256), "addrs": ["198.51.100.%d/24" % n]}]},
        "software": [{"kind": "apt", "name": "package-%04d" % i, "version": "1.%d-%d" % (i, n)} for i in range(1500)],
    }
    json.dump(report, open("%s/%d.json" % (sys.argv[1], n), "w"))
EOF
# A portal takes in eight reports at a time, and one that has waited twenty
# seconds for its turn is told to come back (503), which an agent does. On a
# small machine the last of two hundred can wait that long, so a report told
# to come back is sent again, as its agent would send it, and counted.
one() { # number: one device's report, and how it was answered
	tries=0
	while :; do
		c=$(curl -s -o /dev/null -w '%{http_code} %{time_total}' --max-time 120 -H "Authorization: Bearer $(cat "$DIR/bodies/$1.who")" -H 'Content-Type: application/json' -d "@$DIR/bodies/$1.json" $U/api/v1/report)
		tries=$((tries + 1))
		[ "${c%% *}" = 503 ] && [ $tries -lt 4 ] || break
		echo "$1" >>"$DIR/many.back"
		sleep 2
	done
	echo "$1 $c" >>"$DIR/many.log"
}
began=$(date +%s)
n=0
ALL=""
while [ $n -lt 200 ]; do
	n=$((n + 1))
	one $n &
	ALL="$ALL $!"
done
wait $ALL
took=$(($(date +%s) - began))
check "every one of them is answered yes" "$(grep -c ' 200 ' "$DIR/many.log")" 200
echo "        two hundred reports, each of 300 updates and 1500 packages, sent at once, were all answered after $took seconds; the slowest waited $(sort -k3 -n "$DIR/many.log" | tail -1 | cut -d' ' -f3) seconds; told to come back and sent again: $(cat "$DIR/many.back" 2>/dev/null | wc -l)"
check "within two minutes" "$([ "$took" -lt 120 ] && echo yes)" yes
check "the overview counts them" "$(curl -s -b "$J" $U/dashboard | grep -c '<strong>200</strong><span>devices</span>')" 1
pb_stored "$DIR/many.backup"
check "each device is kept with its 300 updates" "$(grep -c '^{"device":{.*"name":"package-299"' "$DIR/many.backup")" 200
check "and its 1500 packages" "$(grep '^{"software":' "$DIR/many.backup" | grep -c '"name":"package-1499"')" 200
began=$(date +%s)
n=0
ALL=""
while [ $n -lt 200 ]; do
	n=$((n + 1))
	one $n &
	ALL="$ALL $!"
done
wait $ALL
check "the same reports again are all answered yes" "$(grep -c ' 200 ' "$DIR/many.log")" 400
echo "        the same two hundred reports again, with nothing changed in them, took $(($(date +%s) - began)) seconds"
stop "$MANY"
began=$(date +%s%N)
start $((PORT + 5)) many
MANY=$PID
check "the portal starts again with all of them" "$?$(curl -s -b "$J" $U/dashboard | grep -c '<strong>200</strong><span>devices</span>')" 01
echo "        starting with two hundred devices took $((($(date +%s%N) - began) / 1000000)) milliseconds"
check "after two hundred devices reported, twice, the count agrees with a fresh count" "$("$PB" portal test-database software "$PATCHBREECH_DATABASE" 2>&1 | cut -d' ' -f1)" agrees

echo "8. a portal that is killed outright"
before=$(code -b "$J" -d "csrf=$CSRF" -d name=before-the-kill -d kind=manual $U/tags)
kill -9 "$MANY"
wait "$MANY" 2>/dev/null
began=$(date +%s)
start $((PORT + 5)) many
[ $? -eq 0 ] || {
	# It waits until the killed one has not been heard from for a minute.
	for _ in $(seq 1 450); do
		[ "$(code $U/login)" = 200 ] && break
		kill -0 "$PID" 2>/dev/null || break
		sleep 0.2
	done
}
MANY=$PID
took=$(($(date +%s) - began))
check "the next one starts by itself" "$(code $U/login)" 200
check "after waiting to be sure the killed one is gone, about a minute" "$([ "$took" -ge 40 ] && [ "$took" -le 100 ] && echo yes || echo "$took seconds")" yes
check "and says why it waited" "$(grep -c 'level=warn msg="Another portal used this database less than a minute ago. Waiting to see whether it has stopped"' "$DIR/many.out")" 1
check "with what the killed one had answered" "$before$(curl -s -b "$J" $U/tags | grep -c '>before-the-kill<')" 3031
check "and all two hundred devices" "$(curl -s -b "$J" $U/dashboard | grep -c '<strong>200</strong><span>devices</span>')" 1

echo "9. a portal that was frozen, and replaced meanwhile"
stop "$MANY"
pb_database
F1=http://127.0.0.1:$((PORT + 6))
F2=http://127.0.0.1:$((PORT + 7))
start $((PORT + 6)) frozen
FROZEN=$PID
J=$DIR/frozen.jar
signin $F1 frozen "$J"
FC=$CSRF
check "a portal takes a change" "$(code -b "$J" -d "csrf=$FC" -d name=before-it-froze -d kind=manual $F1/tags)" 303
kill -STOP "$FROZEN"
began=$(date +%s)
start $((PORT + 7)) second
[ $? -eq 0 ] || {
	for _ in $(seq 1 450); do
		[ "$(code $F2/login)" = 200 ] && break
		kill -0 "$PID" 2>/dev/null || break
		sleep 0.2
	done
}
SECOND=$PID
check "while it is frozen, a second portal takes its place after a minute" "$(code $F2/login)$([ $(($(date +%s) - began)) -ge 40 ] && echo ' waited')" "200 waited"
J2=$DIR/second.jar
signin $F2 frozen "$J2" # the token is the first portal's: it is the same portal
check "the second has what the first had answered" "$(curl -s -b "$J2" $F2/tags | grep -c '>before-it-froze<')" 1
check "and takes changes" "$(code -b "$J2" -d "csrf=$CSRF" -d name=by-the-second -d kind=manual $F2/tags)" 303
kill -CONT "$FROZEN"
answer=$(code -b "$J" -d "csrf=$FC" -d name=from-the-frozen -d kind=manual $F1/tags)
check "woken, the first is refused its very next change" "$([ "$answer" = 503 ] || [ "$answer" = 000 ] && echo refused || echo "$answer")" refused
gone=no
for _ in $(seq 1 100); do
	kill -0 "$FROZEN" 2>/dev/null || { gone=yes; break; }
	sleep 0.2
done
wait "$FROZEN" 2>/dev/null
check "and stops by itself" "$gone" yes
check "saying why" "$(grep -c 'level=fatal msg="Another portal has taken this one.s place as the writer of its database, so this one stops' "$DIR/frozen.out")" 1
check "it no longer shows anybody what it held" "$(code -b "$J" $F1/tags)" 000
pb_stored "$DIR/frozen.backup"
check "nothing it held reached the database" "$(grep -c '"name":"from-the-frozen"' "$DIR/frozen.backup")" 0
check "what the second wrote is there" "$(grep -c '^{"tag":{"name":"by-the-second"' "$DIR/frozen.backup")$(grep -c '^{"tag":{"name":"before-it-froze"' "$DIR/frozen.backup")" 11
check "and the second is untouched" "$(code -b "$J2" -d "csrf=$CSRF" -d name=still-here -d kind=manual $F2/tags)$(curl -s -b "$J2" $F2/tags | grep -c '>still-here<')" 3031

echo "10. a lost administrator token"
NEW=$DIR/new-token
check "while the portal runs, a new token is refused, and no file is left" "$("$PB" portal new-admin-token "$NEW" 2>&1 | grep -c 'a portal is running on this database. Stop it first')$([ -e "$NEW" ] && echo ' and a file')" 1
stop "$SECOND"
echo keep >"$DIR/exists"
check "a file that exists is not written over" "$("$PB" portal new-admin-token "$DIR/exists" 2>&1 | grep -c 'exists already')$(cat "$DIR/exists")" 1keep
said=$("$PB" portal new-admin-token "$NEW" 2>&1)
check "with the portal stopped, the token is replaced" "$(echo "$said" | grep -c '^The administrator token was replaced. The new one is in ')" 1
check "the new one is 64 characters, in a file only its owner reads" "$(tr -d '\n' <"$NEW" | wc -c | tr -d ' ') $(ls -l "$NEW" | cut -c1-10)" "64 -rw-------"
check "what the command printed does not hold it" "$(echo "$said" | grep -c "$(cat "$NEW")")" 0
start $((PORT + 7)) second
check "the portal starts again" "$(code $F2/login)" 200
check "the old token signs nobody in" "$(curl -s --data-urlencode "token@$DIR/frozen/admin-token" $F2/login | grep -c 'That is not the administrator token.')" 1
check "a session opened with the old token has ended" "$(code -b "$J2" $F2/tags)" 303
J3=$DIR/third.jar
curl -s -o /dev/null -c "$J3" --data-urlencode "token@$NEW" $F2/login
check "the new token signs in" "$(code -b "$J3" $F2/tags)" 200
check "what the portal held is still there" "$(curl -s -b "$J3" $F2/tags | grep -c '>still-here<')" 1
# Two: the frozen portal's and the second portal's, both opened with the one token.
check "the record says the token was replaced, and how many sessions ended" "$(curl -s -b "$J3" "$F2/activity?q=replaced+the+administrator+token" | grep -c 'Replaced the administrator token from the command line, which ended 2 sessions opened with the old one')" 1
stop "$PID"

[ "$fails" -eq 0 ] && echo "all passed" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
