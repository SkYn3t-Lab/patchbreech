#!/bin/sh
# End-to-end test of the programs that language tools install for one person
# (pipx, npm, gem and pip), found and updated by a real agent in a throwaway
# Ubuntu container: an old version of one small program is installed with
# each tool, patchbreech finds it, a job updates it, and the tool itself says
# what is there afterward. The container is thrown away at the end.
#
#   sh tests/toolchains.sh /path/to/patchbreech
#
set -u
PB=$(readlink -f "${1:?usage: software-jobs.sh /path/to/patchbreech}")
. "$(dirname "$0")/database.sh"
pb_database

PORT=${PORTAL_TEST_PORT:-18491}
URL=http://127.0.0.1:$PORT
IMAGE=ubuntu:noble
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	docker rm -f pbtest-agent pbtest-agent-no >/dev/null 2>&1
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
# post path field... -> the address the portal redirects to
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
# await job-path state -> waits up to three minutes for a run in that state
await() {
	n=0
	while [ $n -lt 90 ]; do
		if page "$1" | grep -q "<span class=\"label [a-z]*\">$2</span>"; then return 0; fi
		sleep 2
		n=$((n + 1))
	done
	return 1
}

docker image inspect $IMAGE >/dev/null 2>&1 || docker pull -q $IMAGE >/dev/null || { echo "CANNOT RUN: the image $IMAGE is not available"; exit 3; }
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.3
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)

echo "1. a machine with a person who has installed old programs"
docker run -d --name pbtest-agent --network host -v "$PB":/patchbreech:ro $IMAGE sleep 3600 >/dev/null
inside() { docker exec pbtest-agent "$@"; }
alice() { docker exec -u alice -e HOME=/home/alice pbtest-agent sh -c "$1"; }
inside sh -c 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -qq -y pipx npm ruby python3-pip ca-certificates >/dev/null && useradd -m alice' ||
	{ echo "CANNOT RUN: the tools could not be installed from the Ubuntu archive"; exit 3; }
alice 'pipx install pycowsay==0.0.0.1 >/dev/null &&
	npm install -g --prefix "$HOME/.npm-global" --silent cowsay@1.4.0 &&
	gem install --user-install --no-document rake -v 13.0.0 >/dev/null &&
	pip install --user --break-system-packages -q six==1.15.0' ||
	{ echo "CANNOT RUN: an old version could not be fetched from the registries"; exit 3; }

echo "2. the machine joins, and what is behind is listed"
inside sh -c "echo $TOKEN >/enroll-token"
docker exec -d pbtest-agent /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2 --allow-software
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 60 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
	sleep 2
	n=$((n + 1))
done
check "the machine is listed" "${#DEV}" 12
JOB=$(post /devices/$DEV/act -d do=check)
await "$JOB" done
check "the device was asked what is behind" "$?" 0
# An agent says that a check is done and sends its list right after it.
n=0
while [ $n -lt 90 ] && ! page "/devices/$DEV?q=pycowsay" | grep -q '<strong>pycowsay (alice)</strong>'; do sleep 2; n=$((n + 1)); done
for name in pycowsay cowsay rake six; do
	check "$name is listed as alice's" "$(page "/devices/$DEV?q=$name" | grep -c "<strong>$name (alice)</strong>" | sed 's/^[1-9][0-9]*$/yes/')" yes
done

echo "3. a job updates them"
for name in pycowsay cowsay rake; do
	JOB=$(post /jobs -d "title=$name" -d "device=$DEV" -d mode=match --data-urlencode "match=$name (alice)" -d when=now -d reboot=never)
	await "$JOB" done
	check "the job for $name finished" "$?" 0
done
check "pipx has a newer pycowsay" "$(alice 'pipx list --short' | grep -c '^pycowsay 0.0.0.1$')" 0
check "npm has a newer cowsay" "$(alice 'npm ls -g --prefix "$HOME/.npm-global"' | grep -c 'cowsay@1.4.0')" 0
# gem keeps the old version beside the new one.
check "gem has a newer rake" "$(alice 'ls "$HOME"/.local/share/gem/ruby/*/gems' | grep '^rake-' | grep -vc '^rake-13.0.0$')" 1
check "nothing of alice's belongs to root" "$(inside find /home/alice -user root | wc -l)" 0

echo "4. the system's Python is left alone"
JOB=$(post /jobs -d "title=six" -d "device=$DEV" -d mode=match --data-urlencode "match=six (alice)" -d when=now -d reboot=never)
sleep 20
check "six is as it was" "$(alice 'pip show six 2>/dev/null' | sed -n 's/^Version: //p')" 1.15.0

echo
[ $fails -eq 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
