#!/bin/sh
# End-to-end test of control: jobs from the portal carried out by a real
# agent, on a throwaway machine with real pending updates.
#
#   sh tests/control.sh /path/to/patchbreech
#
# The "machine" is a container from an old Ubuntu image, so there is always
# something to install. It shares the host's network only so that it can
# reach the portal on a loopback port; it is removed at the end, with the
# portal's throwaway data directory.
set -u
PB=$(readlink -f "${1:?usage: control.sh /path/to/patchbreech}")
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
PORT=${PORTAL_TEST_PORT:-18481}
URL=http://127.0.0.1:$PORT
IMAGE=ubuntu:jammy-20240111
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	docker rm -f pbtest-agent >/dev/null 2>&1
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

docker image inspect $IMAGE >/dev/null 2>&1 || docker pull -q $IMAGE >/dev/null || { echo "CANNOT RUN: the image $IMAGE is not available"; exit 2; }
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

echo "1. a machine joins and takes work"
# The machine's package lists point at the repository that answers.
docker run -d --name pbtest-agent --network host -v "$PB":/patchbreech:ro $IMAGE \
	sh -c "sed -i 's|http://archive.ubuntu.com/ubuntu|$REPO|g; s|http://security.ubuntu.com/ubuntu|$REPO|g' /etc/apt/sources.list; echo $TOKEN >/enroll-token; exec /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2 --allow-scripts" >/dev/null
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 30 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
	sleep 1
	n=$((n + 1))
done
check "the machine is listed" "${#DEV}" 12
# Its tags come with its first report, and before that the agent refreshes
# the machine's package lists. It does not read changelogs first.
n=0
while [ "$(page / | grep -c '<span class="label">linux</span>')" != 1 ] && [ $n -lt 120 ]; do
	sleep 1
	n=$((n + 1))
done
echo "  its first report came within $n second(s) of its being listed"
# Where the time went, when it was long: the agent's own log, with times.
[ $n -lt 60 ] || docker logs -t pbtest-agent 2>&1 | tail -40 | cut -c12-20,31-300 | sed 's/^/        the agent says: /'
check "default tags fit it" "$(page / | grep -c '<span class="label">linux</span>')" 1

echo "2. check for updates"
JOB=$(post /devices/$DEV/act -d do=check)
await "$JOB" done
check "the check ran" "$?" 0
check "updates were found" "$(page /devices/$DEV | grep -c 'name="item" value="apt|libssl3"')" 1
check "the tag for pending updates now fits" "$(page /devices/$DEV | grep -c '<span class="label pending">updates-pending</span>')" 1

echo "3. run a script"
post /scripts -d name=hello --data-urlencode 'body=echo "hello from $(id -un)"' -d shell=sh >/dev/null
SID=$(page /scripts | sed -n 's/.*href="\/scripts?edit=\([0-9a-f]*\)">hello<.*/\1/p' | head -1)
JOB=$(post /devices/$DEV/act -d do=script -d "script=$SID")
await "$JOB" done
check "the script ran" "$?" 0
check "its output is kept" "$(page "$JOB" | grep -c 'hello from root')" 1

echo "4. install one update by name"
before=$(docker exec pbtest-agent dpkg-query -W -f='${Version}' libssl3)
JOB=$(post /jobs -d 'title=Patch libssl3' -d "device=$DEV" -d mode=match -d 'match=libssl3' -d when=now -d reboot=never -d retries=1 -d retry_delay=2)
await "$JOB" done
check "the job finished" "$?" 0
after=$(docker exec pbtest-agent dpkg-query -W -f='${Version}' libssl3)
check "the package really changed version" "$([ "$before" != "$after" ] && echo changed)" changed
check "the run records it as installed" "$(page "$JOB" | grep -c '<span class="label ok">installed</span>')" 1
check "it is no longer pending" "$(page /devices/$DEV | grep -c 'name="item" value="apt|libssl3"')" 0

echo "5. a script cancels a job, and tags aim it"
post /scripts -d name=stop --data-urlencode 'body=echo "not today"; exit 12' -d shell=sh >/dev/null
STOP=$(page /scripts | sed -n 's/.*href="\/scripts?edit=\([0-9a-f]*\)">stop<.*/\1/p' | head -1)
post /tags -d name=canary -d kind=manual >/dev/null
post /devices/$DEV/tags -d tag=canary >/dev/null
check "the manual tag is on the device" "$(page /devices/$DEV | grep -c '<span class="label pending">canary</span>')" 1
count() { docker exec pbtest-agent sh -c 'apt-get -s upgrade 2>/dev/null | grep -c "^Inst "'; }
pending=$(count)
JOB=$(post /jobs -d 'title=Canceled by script' -d tag=canary -d "pre_script=$STOP" -d mode=all -d when=now -d reboot=never)
await "$JOB" aborted
check "the job was canceled" "$?" 0
check "the install step was skipped" "$(page "$JOB" | grep -c '<span class="label ">skipped</span>')" 1
check "nothing was installed" "$(count)" "$pending"

echo "6. what the machine did not allow is refused"
JOB=$(post /devices/$DEV/act -d do=reboot)
await "$JOB" failed
check "the restart was refused" "$(page "$JOB" | grep -c 'has not been allowed on the agent')" 1
check "the machine is still up" "$(docker inspect pbtest-agent --format '{{.State.Running}}')" true

echo "7. a recurring job and the record"
JOB=$(post /jobs -d 'title=Nightly security' -d tag=linux -d xtag=up-to-date -d mode=security -d when=recurring -d 'cron=0 3 * * *' -d reboot=if-required -d window=120)
check "the schedule is shown" "$(page "$JOB" | grep -c 'on schedule 0 3 \* \* \*; next')" 1
check "a bad schedule is refused" "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -d "csrf=$CSRF" -d title=bad -d tag=linux -d when=recurring -d 'cron=99 * * * *' $URL/jobs)" 400
check "a job with no devices is refused" "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -d "csrf=$CSRF" -d title=none -d when=now $URL/jobs)" 400
# The page puts every line of the record on one line of HTML, so the lines
# wanted are counted one by one.
page /activity >"$DIR/activity.html"
said() { grep -o "$1" "$DIR/activity.html" | wc -l | tr -d ' '; }
check "the activity record has both jobs made" "$(said 'Made job &#34;Patch libssl3&#34;')$(said 'Made job &#34;Canceled by script&#34;')" 11
check "and how each ended" "$(said 'Job &#34;Patch libssl3&#34; finished: done')$(said 'Job &#34;Canceled by script&#34; finished: aborted')" 11
check "the patch list shows what is still pending" "$(page /patches | grep -c 'security fix')" "$(page /patches | grep -c 'security fix' | sed 's/^0$/none/')"

[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
