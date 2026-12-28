#!/bin/sh
# Live test: updates and rollbacks against throwaway containers.
#
#   sh tests/live.sh /path/to/patchbreech
#
# Needs a Docker engine and network access to pull busybox and alpine. Every
# container it makes carries the scope "pbtest" and has no network, and it
# removes what it made. It never touches a container outside that scope.
set -u
PB=${1:?usage: live.sh /path/to/patchbreech}
fails=0

run() { "$PB" --run-once --scope pbtest --no-pull --stop-timeout 1 --settle 3 "$@" 2>&1; }
id() { docker inspect pbtest-c --format '{{.Id}}'; }
image() { docker inspect pbtest-c --format '{{.Image}}'; }
running() { docker inspect pbtest-c --format '{{.State.Running}}'; }
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
cleanup() {
	docker rm -f pbtest-c >/dev/null 2>&1
	docker rmi -f pbtest:t >/dev/null 2>&1
}
start() { # extra docker-run arguments...
	cleanup
	docker tag busybox:1.36.0 pbtest:t
	docker run -d --name pbtest-c --network none --label patchbreech.scope=pbtest "$@" >/dev/null
}

docker pull -q busybox:1.36.0 >/dev/null && docker pull -q busybox:latest >/dev/null && docker pull -q alpine:latest >/dev/null || { echo "cannot pull test images"; exit 2; }
old=$(docker inspect busybox:1.36.0 --format '{{.Id}}')
new=$(docker inspect busybox:latest --format '{{.Id}}')
# The health check passes on busybox and fails on alpine.
HC='--health-cmd "test ! -e /etc/alpine-release" --health-interval 2s --health-retries 2 --health-timeout 2s'

echo "1. healthy update"
eval start "$HC" pbtest:t sleep 86400
docker tag busybox:latest pbtest:t
out=$(run)
check "summary" "$(echo "$out" | grep -c 'Failed=0 Scanned=1 Updated=1')" 1
check "runs the new image" "$(image)" "$new"
check "is running" "$(running)" true
check "is healthy" "$(docker inspect pbtest-c --format '{{.State.Health.Status}}')" healthy

echo "2. new container fails its health check"
eval start "$HC" pbtest:t sleep 86400
before=$(id)
docker tag alpine:latest pbtest:t
out=$(run)
check "summary" "$(echo "$out" | grep -c 'Failed=1 Scanned=1 Updated=0')" 1
check "says why" "$(echo "$out" | grep -c 'failed its health check; the old container was put back')" 1
check "old container is back" "$(id)" "$before"
check "on the old image" "$(image)" "$old"
check "is running" "$(running)" true

echo "3. new container exits"
start pbtest:t sh -c '[ -e /etc/alpine-release ] || sleep 86400'
before=$(id)
docker tag alpine:latest pbtest:t
out=$(run)
check "summary" "$(echo "$out" | grep -c 'Failed=1 Scanned=1 Updated=0')" 1
check "says why" "$(echo "$out" | grep -c 'exited with status 0; the old container was put back')" 1
check "old container is back" "$(id)" "$before"
check "is running" "$(running)" true

echo "4. new container restarts in a loop"
start --restart unless-stopped pbtest:t sh -c '[ -e /etc/alpine-release ] || sleep 86400'
before=$(id)
docker tag alpine:latest pbtest:t
out=$(run)
check "summary" "$(echo "$out" | grep -c 'Failed=1 Scanned=1 Updated=0')" 1
check "says why" "$(echo "$out" | grep -c 'keeps restarting; the old container was put back')" 1
check "old container is back" "$(id)" "$before"
check "is running" "$(running)" true

echo "5. the labels of Watchtower are heeded"
held() { # what to say, the label, how many containers are looked at, words the log must have
	start --label "com.centurylinklabs.watchtower.$2" pbtest:t sleep 86400
	before=$(id)
	docker tag busybox:latest pbtest:t
	out=$(run)
	check "$1: looked at" "$(echo "$out" | grep -c "Failed=0 Scanned=$3 Updated=0")" 1
	check "$1: nothing was changed" "$(id) $(image) $(running)" "$before $old true"
	[ -z "$4" ] || check "$1: the log says there is one" "$(echo "$out" | grep -c "$4")" 1
}
held "enable=false" enable=false 0 ""
held "monitor-only=true" monitor-only=true 1 "Update available for pbtest-c"
# The command is not in the container, so it fails and the update is not made.
start --label com.centurylinklabs.watchtower.lifecycle.pre-update=/dump.sh pbtest:t sleep 86400
before=$(id)
docker tag busybox:latest pbtest:t
out=$(run)
check "a command before an update that fails: summary" "$(echo "$out" | grep -c 'Failed=1 Scanned=1 Updated=0')" 1
check "a command before an update that fails: says why" "$(echo "$out" | grep -c 'its pre-update command failed, so nothing was changed')" 1
check "a command before an update that fails: nothing was changed" "$(id) $(image) $(running)" "$before $old true"
start --label com.centurylinklabs.watchtower.enable=true pbtest:t sleep 86400
docker tag busybox:latest pbtest:t
check "enable=true is updated, asked for labeled ones alone" "$(run --label-enable | grep -c 'Failed=0 Scanned=1 Updated=1') $(image)" "1 $new"

echo "6. nothing is left behind"
cleanup
check "no renamed old container" "$(docker ps -a --format '{{.Names}}' | grep -c patchbreech-old)" 0

docker rmi busybox:1.36.0 busybox:latest alpine:latest >/dev/null 2>&1
[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
