#!/bin/sh
# Run ON a throwaway Linux machine, as a user who may use sudo and the
# container engine. End-to-end test of a patch in place: the packages inside
# a running container are updated by a job that names the kind, and the
# portal says that it was done, and that it is lost once the container has
# been made again.
#
#   sh tests/in-place.sh /path/to/patchbreech
#
# A portal on a loopback port with a database of its own, a real agent run
# as root with a folder of the test's own, and three containers of old
# images: one of Alpine, one of a minimal Rocky Linux, and one of Alpine
# whose files cannot be written. Other containers on the machine are read
# and never changed. Takes about four minutes.
set -u
PB=$(readlink -f "${1:?usage: in-place.sh /path/to/patchbreech}")
PORT=${INPLACE_TEST_PORT:-18519}
URL=http://127.0.0.1:$PORT
PRE=pbpatch-$$
fails=0
PID=
DIR=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }

for tool in curl sudo docker; do
	command -v "$tool" >/dev/null || { echo "CANNOT RUN: $tool is not installed"; exit 3; }
done
docker info >/dev/null 2>&1 || { echo "CANNOT RUN: no container engine answers this account on this machine"; exit 3; }
[ "$(code "$URL/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $PORT"; exit 3; }
. "$(dirname "$0")/database.sh"
pb_database
DIR=$(mktemp -d)
chmod 755 "$DIR"
JAR=$DIR/cookies
finish() {
	[ ! -s "$DIR/agent.pid" ] || sudo kill "$(cat "$DIR/agent.pid")" 2>/dev/null
	[ "$fails" = 0 ] || grep -v 'Ran a command' "$DIR/agent.log" | cut -c1-300 | tail -40 | sed 's/^/        the agent says: /'
	docker rm -f "$PRE-web" "$PRE-small" "$PRE-fixed" >/dev/null 2>&1
	[ -z "$PID" ] || { kill "$PID"; wait "$PID"; } 2>/dev/null
	pb_databases_drop
	sudo rm -rf "$DIR"
	[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
	exit "$fails"
}
trap finish EXIT

page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
state() { page "$1" | sed -n 's/.*<summary><strong>[^<]*<\/strong> <span class="label [a-z ]*">\([a-z]*\)<\/span>.*/\1/p' | head -1; }
settle() {
	n=0
	while [ $n -lt 400 ]; do
		case $(state "$1") in "" | queued | running | held) ;; *) return ;; esac
		sleep 2
		n=$((n + 2))
	done
	echo "        still not done: $(state "$1")"
}
job() { JOB=$(post /jobs -d when=now -d reboot=never -d "device=$DEV" -d mode=match "$@"); settle "$JOB"; }
scan() { JOB=$(post "/devices/$DEV/act" -d do=check); settle "$JOB"; }
offered() { page "/devices/$DEV" | grep -c "name=\"item\" value=\"container-packages|$PRE-$1\""; }
of() { page "/containers?q=$PRE-$1" | sed -n "s/.*href=\"\(\/containers\/[^\"]*\)\">$PRE-$1<.*/\1/p" | head -1; }
behind() {
	case $1 in
	web) docker exec -u 0 "$PRE-web" sh -c 'apk update >/dev/null && apk list -u 2>/dev/null | grep -c "upgradable from"' ;;
	small) docker exec -u 0 "$PRE-small" sh -c 'microdnf upgrade --assumeno --refresh 2>/dev/null' | grep -c '^Nothing to do' ;;
	esac
}

echo "1. three containers of old images"
docker run -d --name "$PRE-web" alpine:3.20.0 sleep 3000 >/dev/null
docker run -d --name "$PRE-small" --memory 768m rockylinux:9.3-minimal sleep 3000 >/dev/null
docker run -d --name "$PRE-fixed" --read-only alpine:3.20.0 sleep 3000 >/dev/null
"$PB" portal --listen "127.0.0.1:$PORT" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code "$URL/login")" = 200 ] && break
	sleep 0.5
done
code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" "$URL/login" >/dev/null
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$JAR" -d "csrf=$CSRF" "$URL/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"
sudo sh -c 'echo $$ >"$1/agent.pid"; exec "$2" agent --portal "$3" --enroll-file "$1/enroll" --state "$1/agent.json" --poll 2 --osv ""' sh "$DIR" "$PB" "$URL" >"$DIR/agent.log" 2>&1 &
DEV=
n=0
while [ -z "$DEV" ] && [ $n -lt 300 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
	sleep 1
	n=$((n + 1))
done
scan
scan
check "each has something out of date inside" "$(offered web) $(offered small)" "1 1"
check "and is as its image left it" "$([ "$(behind web)" -gt 0 ] && echo yes) $(behind small)" "yes 0"
web=$(docker inspect -f '{{.Id}} {{.State.StartedAt}}' "$PRE-web")

echo "2. a job for everything, and one that names the kind"
job -d "title=All of it" --data-urlencode "match=$PRE-*"
check "without its kind it is left alone" "$([ "$(behind web)" -gt 0 ] && echo yes) $(offered web)" "yes 1"
job -d "title=In place" --data-urlencode "match=$PRE-[ws]*" -d provider=container-packages
check "the job is done" "$(state "$JOB")" "done"
[ "$(state "$JOB")" = done ] || page "$JOB" | sed 's/<[^>]*>/ /g' | grep -iE 'could not|cannot|unable|failed|error|does not' | cut -c1-500 | head -12
check "Alpine has nothing newer any more" "$(behind web)" 0
check "nor has the minimal Rocky Linux" "$(behind small)" 1
check "it is the same container, started again" "$(docker inspect -f '{{.Id}} {{.State.Running}}' "$PRE-web") $([ "$(docker inspect -f '{{.State.StartedAt}}' "$PRE-web")" != "${web#* }" ] && echo again)" "${web%% *} true again"
check "nothing is pending in them" "$(offered web) $(offered small)" "0 0"
check "the page says that it was patched" "$(page "$(of web)" | grep -c 'Its packages were updated in place')" 1

echo "3. one whose files cannot be written"
job -d "title=The fixed one" --data-urlencode "match=$PRE-fixed" -d provider=container-packages
check "it is not tried" "$(docker exec -u 0 "$PRE-fixed" sh -c 'apk list -I 2>/dev/null | grep -c "^musl-1.2.5-r0 "')" 1
check "and the device's page says why" "$(page "/devices/$DEV" | grep -c 'The files of this container cannot be written' | sed 's/^[1-9][0-9]*$/yes/')" yes

echo "4. made again from the same image"
docker rm -f "$PRE-web" >/dev/null
docker run -d --name "$PRE-web" alpine:3.20.0 sleep 3000 >/dev/null
scan
check "the page says that the patch is lost" "$(page "$(of web)" | grep -c 'A patch is lost')" 1
check "and it is pending again" "$(offered web)" 1
