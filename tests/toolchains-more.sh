#!/bin/sh
# End-to-end test of more programs that tools install for one person, found
# and updated by a real agent in throwaway containers: uv's tools, programs
# built by go install and cargo install, rustup itself, and pip's packages in a
# Python that the system does not manage. Each tool is fetched from its maker
# and held to the checksum the maker publishes; an old version of one small
# program is installed with it, patchbreech finds it, a job updates it, and the
# tool itself says what is there afterward. The containers are thrown away at
# the end.
#
#   sh tests/toolchains-more.sh /path/to/patchbreech
#
set -u
PB=$(readlink -f "${1:?usage: toolchains-more.sh /path/to/patchbreech}")
. "$(dirname "$0")/database.sh"
pb_database

PORT=${PORTAL_TEST_PORT:-18491}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

# What is fetched, and the checksum its maker publishes beside it.
UV=0.14.0
UV_SUM=5ef099434875a9c9178db4c6d058b829f9b0619aaf9258ee38dec848acc216b9
GO=1.27.5
GO_SUM=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
RUSTUP=1.28.1
RUSTUP_SUM=a3339fb004c3d0bb9862ba0bce001861fe5cbde9c10d16591eb3f39ee6cd3e7f
RUST=1.100.0
# pycowsay's two wheels on PyPI. A tool installed as "pycowsay==0.0.0.1" stays
# there, as uv keeps to what it was installed with; so it comes unpinned from an
# index of the test's own, which offers 0.0.0.2 only later, as PyPI did.
WHEELS=https://files.pythonhosted.org/packages
OLD_WHEEL=ee/a6/8fb6d569c59e0e3622f10ae39594cbc57f8e5f36517291e221bd156002ef/pycowsay-0.0.0.1-py3-none-any.whl
OLD_WHEEL_SUM=47d1034835b487cb790767496d8a5649c411e0185a97d93bb99d214a2ba91d4c
NEW_WHEEL=eb/bd/17f894b13037499e615048a6daeb9cae28142ee85ce6eb8d24d10504860b/pycowsay-0.0.0.2-py3-none-any.whl
NEW_WHEEL_SUM=5c03d8a9c7666ec102aaed4bbd6c7d35228489ce236f95f6e5d079529c6a5050
INDEX=http://127.0.0.1:18499/

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	docker rm -f pbtest-tools pbtest-python >/dev/null 2>&1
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
# await job-path state -> waits up to fifteen minutes for a run in that state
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
# listed device name -> yes when the device's page lists that program
listed() { page "/devices/$1?q=$(echo "$2" | cut -d' ' -f1)" | grep -c "<strong>$2</strong>" | sed 's/^[1-9][0-9]*$/yes/'; }
# enroll container -> the device it became, once it has reported
enroll() {
	docker exec "$1" sh -c "echo $TOKEN >/enroll-token"
	docker exec -d "$1" /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2 --allow-software
	n=0
	dev=""
	while [ -z "$dev" ] && [ $n -lt 60 ]; do
		dev=$(page / | sed -n "s/.*href=\"\/devices\/\([0-9a-f]*\)\">$1<.*/\1/p" | head -1)
		sleep 2
		n=$((n + 1))
	done
	echo "$dev"
}
# update device "name (who)" -> runs a job for it and says whether it finished
update() {
	job=$(post /jobs -d "title=$2" -d "device=$1" -d mode=match --data-urlencode "match=$2" -d when=now -d reboot=never)
	await "$job" done
	ended=$?
	check "the job for $2 finished" "$ended" 0
	# What the run said, when it did not finish well.
	[ "$ended" = 0 ] || page "$job" | sed 's/<[^>]*>/ /g' | tr -s ' \t' ' ' | grep -A4 -m3 -F "$2" | cut -c1-400
}

for image in ubuntu:noble python:3.13-slim; do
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

echo "1. a machine with a person who has installed old programs with uv, go, cargo and rustup"
docker run -d --name pbtest-tools --hostname pbtest-tools --network host -v "$PB":/patchbreech:ro ubuntu:noble sleep 7200 >/dev/null
inside() { docker exec pbtest-tools sh -c "$1"; }
alice() { docker exec -u alice -e HOME=/home/alice -e PATH=/home/alice/.cargo/bin:/home/alice/.local/bin:/usr/local/go/bin:/usr/bin:/bin pbtest-tools sh -c "$1"; }
inside 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -qq -y ca-certificates curl gcc libc6-dev python3-minimal >/dev/null && useradd -m alice' ||
	{ echo "CANNOT RUN: curl and a C compiler could not be installed from the Ubuntu archive"; exit 3; }
inside "curl -fsSL --max-time 300 -o /tmp/go.tgz https://go.dev/dl/go$GO.linux-amd64.tar.gz && echo '$GO_SUM  /tmp/go.tgz' | sha256sum -c - >/dev/null && tar -C /usr/local -xzf /tmp/go.tgz && rm /tmp/go.tgz" ||
	{ echo "CANNOT RUN: Go $GO could not be fetched, or its checksum did not match"; exit 3; }
alice "mkdir -p ~/.local/bin && curl -fsSL --max-time 300 -o /tmp/uv.tgz https://github.com/astral-sh/uv/releases/download/$UV/uv-x86_64-unknown-linux-gnu.tar.gz &&
	echo '$UV_SUM  /tmp/uv.tgz' | sha256sum -c - >/dev/null && tar -xzf /tmp/uv.tgz -C ~/.local/bin --strip-components 1 && rm /tmp/uv.tgz" ||
	{ echo "CANNOT RUN: uv $UV could not be fetched, or its checksum did not match"; exit 3; }
alice "curl -fsSL --max-time 300 -o /tmp/rustup-init https://static.rust-lang.org/rustup/archive/$RUSTUP/x86_64-unknown-linux-gnu/rustup-init &&
	echo '$RUSTUP_SUM  /tmp/rustup-init' | sha256sum -c - >/dev/null && chmod +x /tmp/rustup-init &&
	/tmp/rustup-init -y -q --no-modify-path --profile minimal --default-toolchain $RUST >/dev/null 2>&1 && rm /tmp/rustup-init" ||
	{ echo "CANNOT RUN: rustup $RUSTUP or Rust $RUST could not be fetched, or the checksum did not match"; exit 3; }
# wheel url checksum -> puts the wheel into the index, held to its checksum
wheel() { inside "f=/srv/index/pycowsay/\$(basename $1); curl -fsSL --max-time 60 -o \$f $WHEELS/$1 && echo '$2  '\$f | sha256sum -c - >/dev/null"; }
inside 'mkdir -p /srv/index/pycowsay' && wheel $OLD_WHEEL $OLD_WHEEL_SUM ||
	{ echo "CANNOT RUN: pycowsay 0.0.0.1 could not be fetched from PyPI, or its checksum did not match"; exit 3; }
docker exec -d pbtest-tools python3 -m http.server 18499 --bind 127.0.0.1 --directory /srv/index
sleep 1
alice "uv tool install -q pycowsay --index-url $INDEX" && wheel $NEW_WHEEL $NEW_WHEEL_SUM ||
	{ echo "CANNOT RUN: pycowsay could not be installed from the test's index, or 0.0.0.2 could not be added to it"; exit 3; }
alice 'go install mvdan.cc/gofumpt@v0.10.0 &&
	cargo install -q names --version 0.13.0' ||
	{ echo "CANNOT RUN: an old version could not be fetched from PyPI, the Go module proxy or crates.io"; exit 3; }

echo "2. the machine joins, and what is behind is listed"
DEV=$(enroll pbtest-tools)
check "the machine is listed" "${#DEV}" 12
JOB=$(post /devices/$DEV/act -d do=check)
await "$JOB" done
check "the device was asked what is behind" "$?" 0
n=0
while [ $n -lt 90 ] && [ "$(listed "$DEV" 'pycowsay (alice)')" != yes ]; do sleep 2; n=$((n + 1)); done
for item in 'pycowsay (alice)' 'gofumpt (alice)' 'names (alice)' 'rustup (alice)'; do
	check "$item is listed" "$(listed "$DEV" "$item")" yes
done

echo "3. a job updates each"
for item in 'pycowsay (alice)' 'gofumpt (alice)' 'names (alice)' 'rustup (alice)'; do
	update "$DEV" "$item"
done
check "uv has a newer pycowsay" "$(alice 'uv tool list' | grep -c '^pycowsay v0.0.0.2$')" 1
check "go built a newer gofumpt" "$(alice 'go version -m /home/alice/go/bin/gofumpt' | grep -c 'mvdan.cc/gofumpt	v0.10.0')" 0
check "cargo has a newer names" "$(alice 'cargo install --list' | grep -c '^names v0.13.0:$')" 0
check "rustup is newer" "$(alice 'rustup --version 2>/dev/null' | grep -c "^rustup $RUSTUP ")" 0
check "nothing of alice's belongs to root" "$(inside 'find /home/alice -user root | wc -l')" 0

echo "4. pip, in a Python the system does not manage"
docker run -d --name pbtest-python --hostname pbtest-python --network host -v "$PB":/patchbreech:ro python:3.13-slim sleep 3600 >/dev/null
docker exec pbtest-python sh -c 'pip install -q --root-user-action=ignore --disable-pip-version-check six==1.15.0' ||
	{ echo "CANNOT RUN: an old six could not be fetched from PyPI"; exit 3; }
PY=$(enroll pbtest-python)
check "the second machine is listed" "${#PY}" 12
JOB=$(post /devices/$PY/act -d do=check)
await "$JOB" done
n=0
while [ $n -lt 90 ] && [ "$(page "/devices/$PY?q=six" | grep -c '<strong>six</strong>')" = 0 ]; do sleep 2; n=$((n + 1)); done
check "six is listed" "$(page "/devices/$PY?q=six" | grep -c '<strong>six</strong>' | sed 's/^[1-9][0-9]*$/yes/')" yes
update "$PY" six
check "pip has a newer six" "$(docker exec pbtest-python pip show six 2>/dev/null | sed -n 's/^Version: //p' | grep -c '^1.15.0$')" 0

echo
[ $fails -eq 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
