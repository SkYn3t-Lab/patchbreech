#!/bin/sh
# End-to-end test of the jobs that install, uninstall and roll back named
# software, carried out by a real agent in a throwaway Ubuntu container.
#
#   sh tests/software-jobs.sh /path/to/patchbreech
#
set -u
PB=$(readlink -f "${1:?usage: software-jobs.sh /path/to/patchbreech}")
. "$(dirname "$0")/database.sh"
pb_database

# This test fetches real packages from Ubuntu's repository: the archive
# itself, or the first mirror of it that answers when it does not, which
# has happened. If none answers, say so and stop: every failure further
# down would only look like a fault in the program. Exit status 3 means
# "could not run", which is neither a pass nor a failure of what is tested.
REPO=
for r in http://archive.ubuntu.com/ubuntu http://ftp.osuosl.org/pub/ubuntu http://mirrors.edge.kernel.org/ubuntu; do
	if [ "$(curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$r/dists/noble/InRelease")" = 200 ]; then
		REPO=$r
		break
	fi
done
if [ -z "$REPO" ]; then
	echo "CANNOT RUN: neither the Ubuntu archive nor a mirror of it answers from this machine, and this test installs from it"
	exit 3
fi
[ "$REPO" = http://archive.ubuntu.com/ubuntu ] || echo "the Ubuntu archive does not answer; using its mirror $REPO"
PORT=${PORTAL_TEST_PORT:-18482}
URL=http://127.0.0.1:$PORT
IMAGE=ubuntu:jammy-20240111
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

echo "1. a machine joins that lets jobs change its software"
# The machine's package lists point at the repository that answers.
docker run -d --name pbtest-agent --network host -v "$PB":/patchbreech:ro $IMAGE \
	sh -c "sed -i 's|http://archive.ubuntu.com/ubuntu|$REPO|g; s|http://security.ubuntu.com/ubuntu|$REPO|g' /etc/apt/sources.list; echo $TOKEN >/enroll-token; exec /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2 --allow-software" >/dev/null
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 30 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
	sleep 1
	n=$((n + 1))
done
check "the machine is listed" "${#DEV}" 12
sleep 5
check "the machine is listed" "${#DEV}" 12
inside() { docker exec pbtest-agent "$@"; }
installed() { inside dpkg-query -W -f='${Version}' "$1" 2>/dev/null; }
# software what source names -> the address of the job it makes for the machine
software() {
	post /jobs -d "title=$1 $3" -d "device=$DEV" -d mode=none -d when=now -d reboot=never -d "sw_do=$1" -d "sw_source=$2" --data-urlencode "sw_names=$3"
}

# A small package of which Ubuntu keeps two versions, so that there is one
# to go back to. The first report has refreshed the lists by the time the
# first job runs.
JOB=$(post /devices/$DEV/act -d do=check)
await "$JOB" done
PKG=""
for p in less rsync wget tzdata; do
	if [ "$(inside apt-cache madison $p | awk '{print $3}' | sort -u | wc -l)" -ge 2 ]; then PKG=$p; break; fi
done
[ -n "$PKG" ] || { echo "CANNOT RUN: none of the packages has two versions in $REPO"; exit 3; }
inside apt-get remove -y $PKG >/dev/null 2>&1

echo "2. install $PKG by a job"
JOB=$(software install apt $PKG)
await "$JOB" done
check "the job finished" "$?" 0
newest=$(installed $PKG)
check "it is installed" "$([ -n "$newest" ] && echo yes)" yes

echo "3. roll it back to the version before"
JOB=$(software rollback apt $PKG)
await "$JOB" done
check "the job finished" "$?" 0
check "an older version is there" "$(inside dpkg --compare-versions "$(installed $PKG)" lt "$newest" && echo older)" older

echo "4. uninstall it"
JOB=$(software uninstall apt $PKG)
await "$JOB" done
check "the job finished" "$?" 0
check "it is gone" "$(inside dpkg-query -W -f='${db:Status-Status}' $PKG 2>/dev/null | grep -c '^installed$')" 0
check "the run records it as removed" "$(page "$JOB" | grep -c '<span class="label ok">removed</span>')" 1

echo "5. a package that others need is not taken off"
JOB=$(software install apt jq)
await "$JOB" done
check "jq was installed" "$?" 0
JOB=$(software uninstall apt libonig5)
await "$JOB" failed
check "the job failed" "$?" 0
check "it names what needs it" "$([ "$(page "$JOB" | grep -c 'libjq1')" -gt 0 ] && echo yes)" yes
check "it is still there" "$([ -n "$(installed libonig5)" ] && echo yes)" yes

echo "6. a kernel and the package manager are left alone"
JOB=$(software uninstall apt apt)
await "$JOB" failed
check "the job was refused" "$(page "$JOB" | grep -c 'part of the package manager')" 1

echo "7. an agent that was not allowed refuses"
docker rm -f pbtest-agent >/dev/null
TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
docker run -d --name pbtest-agent-no --network host -v "$PB":/patchbreech:ro $IMAGE \
	sh -c "echo $TOKEN >/enroll-token; exec /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2" >/dev/null
n=0
NO=""
while [ -z "$NO" ] && [ $n -lt 30 ]; do
	NO=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | grep -v "$DEV" | head -1)
	sleep 1
	n=$((n + 1))
done
DEV=$NO
JOB=$(software install apt jq)
await "$JOB" failed
check "the job was refused" "$([ "$(page "$JOB" | grep -c -- '--allow-software')" -gt 0 ] && echo yes)" yes

echo
if [ "$fails" = 0 ]; then echo "software jobs: all passed"; else echo "software jobs: $fails failed"; exit 1; fi
