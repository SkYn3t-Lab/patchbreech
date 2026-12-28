#!/bin/sh
# End-to-end test of the container updater's web interface: what a request can
# start and read when the updater runs by itself, without a portal.
#
#   sh tests/ask.sh /path/to/patchbreech
#
# Makes two containers of its own on this machine's container engine and starts
# the updater for those alone. No registry is asked: a "new version" is another
# image given the same tag. Everything it made is removed when it ends.
set -u
PB=${1:?usage: ask.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pbask-$$
BASE=alpine:3.20.0
PORT=${ASK_TEST_PORT:-18670}
AT=http://127.0.0.1:$PORT/v1
UPID=''
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	[ -z "$UPID" ] || { kill "$UPID" 2>/dev/null; wait "$UPID" 2>/dev/null; }
	docker ps -aq --filter "name=^$PRE-" | xargs -r docker rm -fv >/dev/null 2>&1
	docker images --format '{{.Repository}}:{{.Tag}}' | grep "^$PRE/" | xargs -r docker rmi -f >/dev/null 2>&1
	rm -rf "$DIR"
}
trap finish EXIT
cannot() { echo "CANNOT RUN: $1"; exit 3; }
docker info >/dev/null 2>&1 || cannot "this test starts containers, and no container engine answers this account on this machine"
command -v curl >/dev/null || cannot "this test needs curl, which is not on this machine"
command -v python3 >/dev/null || cannot "this test reads the answers with python3, which is not on this machine"
docker image inspect $BASE >/dev/null 2>&1 || docker pull -q $BASE >/dev/null 2>&1 || cannot "the image $BASE could not be pulled"

version() { # name, version
	mkdir -p "$DIR/$1"
	printf 'FROM %s\nLABEL version=%s\nCMD ["sh","-c","trap \\"exit 0\\" TERM; while :; do sleep 0.2; done"]\n' $BASE "$2" >"$DIR/$1/Dockerfile"
	docker build -q -t "$PRE/$1:test" "$DIR/$1" >/dev/null 2>"$DIR/build.err" || cannot "the engine does not build an image"
}
now() { docker inspect -f '{{index .Config.Labels "version"}}' "$PRE-$1" 2>/dev/null; }
ask() { # method, path: the answer goes to a file, its status is printed
	curl -s --max-time 90 -o "$DIR/answer" -w '%{http_code}' -X "$1" -H "@$DIR/header" "$AT/$2"
}
says() { python3 -c 'import json,sys; a=json.load(open(sys.argv[1])); print(eval(sys.argv[2], {"a": a}))' "$DIR/answer" "$1"; }

for c in one two; do
	version $c 1
	docker run -d --name "$PRE-$c" --memory 64m "$PRE/$c:test" >/dev/null || cannot "the container did not start"
	version $c 2
done
head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n' >"$DIR/token"
printf 'Authorization: Bearer %s' "$(cat "$DIR/token")" >"$DIR/header"
"$PB" run --no-schedule --no-pull --settle 1 --stop-timeout 5 --api-listen "127.0.0.1:$PORT" --api-token-file "$DIR/token" "$PRE-.*" >"$DIR/log" 2>&1 &
UPID=$!
n=0
until curl -s --max-time 2 -o /dev/null "$AT/health"; do
	n=$((n + 1))
	[ $n -lt 20 ] || { echo "  FAIL  the updater does not answer:"; tail -5 "$DIR/log"; exit 1; }
	sleep 1
done

echo "1. who may ask"
check "health needs no token" "$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' "$AT/health")" 200
check "everything else does" "$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' "$AT/containers")" 401
check "and refuses a wrong one" "$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' -H 'Authorization: Bearer wrong-wrong-wrong-wrong' "$AT/containers")" 401
check "the token is not in the log" "$(grep -c "$(cat "$DIR/token")" "$DIR/log")" 0

echo "2. a look changes nothing"
check "the look is answered" "$(ask POST check)" 200
check "and finds both" "$(says 'a["summary"]["available"]')" 2
check "neither was changed" "$(now one) $(now two)" "1 1"
check "the list is answered" "$(ask GET containers)" 200
check "and says an update waits" "$(says 'sorted(c["update_available"] for c in a["containers"])')" "[True, True]"

echo "3. one container is updated by its name"
check "the run is answered" "$(ask POST "update?container=$PRE-one")" 200
check "one was updated" "$(says 'a["summary"]["updated"]')" 1
check "and it is the one that was named" "$(now one) $(now two)" "2 1"

echo "4. the rest, without waiting for it"
check "the answer comes at once" "$(ask POST 'update?async=true')" 202
n=0
while [ "$(now two)" != 2 ] && [ $n -lt 30 ]; do n=$((n + 1)); sleep 1; done
check "and the run was made" "$(now two)" 2
sleep 2

echo "5. what is told afterward"
check "the history is answered" "$(ask GET 'history?limit=10')" 200
check "and has the three runs" "$(says 'a["count"]')" 3
check "the numbers are answered" "$(ask GET metrics)" 200
check "for Prometheus" "$(grep -c '^# TYPE .*scans_total counter' "$DIR/answer")" 1
check "the settings are answered" "$(ask GET config)" 200
check "without the token" "$(grep -c "$(cat "$DIR/token")" "$DIR/answer")" 0
check "an address that is not there says so" "$(ask GET nothing)" 404

if [ $fails -eq 0 ]; then echo "all passed"; else echo "$fails failed"; tail -20 "$DIR/log"; exit 1; fi
