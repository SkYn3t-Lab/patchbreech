#!/bin/sh
# End-to-end test of how a job goes about its devices: a limit of updates a
# run, a wait between steps, a job that follows another, a device that joins
# later, spread start times, downloading ahead, and the machine's own
# commands before and after, with two real agents in throwaway Ubuntu
# containers.
#
#   sh tests/job-steps.sh /path/to/patchbreech
#
set -u
PB=$(readlink -f "${1:?usage: job-steps.sh /path/to/patchbreech}")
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
PORT=${PORTAL_TEST_PORT:-18483}
URL=http://127.0.0.1:$PORT
IMAGE=ubuntu:jammy-20240111
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
# text of a page, without its marks, for whoever reads why something failed
words() { page "$1" | sed 's/<[^>]*>/ /g' | tr -s ' \t\n' ' ' | cut -c1-2500; echo; }
finish() {
	if [ "$fails" != 0 ]; then
		for m in pbtest-one pbtest-two; do echo "--- $m"; docker logs --tail 25 "$m" 2>&1 | cut -c1-300; done
		echo "--- the portal"
		tail -25 "$DIR/portal.log" | cut -c1-300
	fi
	docker rm -f pbtest-one pbtest-two >/dev/null 2>&1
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


# agent name -> a machine with two pending updates to take, and commands of
# its own before and after every job
agent() {
	TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
	docker run -d --name "$1" --network host -v "$PB":/patchbreech:ro $IMAGE sh -c "
		sed -i 's|http://archive.ubuntu.com/ubuntu|$REPO|g; s|http://security.ubuntu.com/ubuntu|$REPO|g' /etc/apt/sources.list
		printf '#!/bin/sh\necho before >>/order\n' >/before
		printf '#!/bin/sh\necho after >>/order\n' >/after
		chmod 755 /before /after
		echo $TOKEN >/enroll-token
		exec /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2 --allow-scripts --run-before /before --run-after /after" >/dev/null
}
ids() { page / | sed -n 's/.*href="\/devices\/\([0-9a-f]\{12\}\)".*/\1/p' | sort -u; }
joined() { # how many
	n=0
	while [ "$(ids | wc -l)" -lt "$1" ] && [ $n -lt 40 ]; do sleep 1; n=$((n + 1)); done
	check "$1 machine(s) are listed" "$(ids | wc -l)" "$1"
	sleep 8
}
# job title field... -> the job's address
job() {
	t=$1
	shift
	case "$*" in *when=*) ;; *) set -- -d when=now "$@" ;; esac
	post /jobs -d "title=$t" -d reboot=never "$@"
}
left() { page "$1" | grep -c 'Left for the next run'; }

echo "1. a limit of one update in a run, between the machine's own commands"
agent pbtest-one
joined 1
ONE=$(ids)
FIRST=$(job limited -d "device=$ONE" -d mode=all -d max_changes=1)
await "$FIRST" done
check "the job finished" "$?" 0
check "the commands ran around it" "$(docker exec pbtest-one cat /order | tr '\n' ' ')" "before after "
check "what was over the limit is left" "$([ "$(left "$FIRST")" -gt 0 ] && echo yes)" yes
[ "$fails" = 0 ] || words "$FIRST"

echo "2. a job that follows it"
FOLLOW=$(job follows -d "device=$ONE" -d mode=none -d "after_job=${FIRST#/jobs/}")
await "$FOLLOW" done
check "the following job ran" "$?" 0

echo "3. a job that also takes in a machine that joins later"
LATE=$(job late -d tag=linux -d mode=none -d "take_until=$(date -d '+1 day' +%Y-%m-%dT%H:%M)")
await "$LATE" done
check "the first machine ran it" "$?" 0
agent pbtest-two
joined 2
TWO=$(ids | grep -v "$ONE")
runs() { page "$1" | grep -c '<details class="run"'; }
n=0
while [ "$(runs "$LATE")" -lt 2 ] && [ $n -lt 30 ]; do sleep 2; n=$((n + 1)); done
check "the machine that joined got it" "$(runs "$LATE")" 2
[ "$fails" = 0 ] || words "$LATE"

echo "4. the next step waits"
SLOW=$(job slow -d "device=$ONE" -d "device=$TWO" -d mode=none -d rollout=serial -d step_wait=2)
sleep 60
check "only one has run after a minute" "$(page "$SLOW" | grep -c '<span class="label [a-z]*">done</span>')" 1
sleep 120
check "both have run after three" "$(page "$SLOW" | grep -c '<span class="label [a-z]*">done</span>')" 2

echo "5. downloading ahead of a job an hour from now installs nothing"
docker exec pbtest-two apt-get clean
before=$(docker exec pbtest-two dpkg-query -W | sha256sum)
job ahead -d "device=$TWO" -d mode=all -d when=once -d "at=$(date -d '+1 hour' +%Y-%m-%dT%H:%M)" -d ahead_hours=2 -d spread=on >/dev/null
n=0
while [ "$(docker exec pbtest-two sh -c 'ls /var/cache/apt/archives/*.deb 2>/dev/null | wc -l')" -eq 0 ] && [ $n -lt 45 ]; do sleep 2; n=$((n + 1)); done
check "packages are there" "$([ "$(docker exec pbtest-two sh -c 'ls /var/cache/apt/archives/*.deb 2>/dev/null | wc -l')" -gt 0 ] && echo yes)" yes
check "nothing was installed" "$(docker exec pbtest-two dpkg-query -W | sha256sum)" "$before"

echo
if [ "$fails" = 0 ]; then echo "job steps: all passed"; else echo "job steps: $fails failed"; exit 1; fi
