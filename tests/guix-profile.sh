#!/bin/sh
# End-to-end test of a person's Guix profile on a system that is not Guix
# System, found and updated by a real agent in a throwaway Ubuntu container:
# Guix 1.5.0 from its maker, held to its signature, puts hello 2.12.2 in the
# person's profile; the person's "guix pull" then knows a newer hello, which
# patchbreech finds and a job installs. The container is thrown away at the end.
#
#   sh tests/guix-profile.sh /path/to/patchbreech
#
# "guix pull" fetches Guix's whole history and builds it: about an hour, and
# 2 to 3 GB of memory, so the container is held to GUIX_TEST_MEMORY (2500m).
set -u
PB=$(readlink -f "${1:?usage: guix-profile.sh /path/to/patchbreech}")
. "$(dirname "$0")/database.sh"
pb_database

PORT=${PORTAL_TEST_PORT:-18491}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
MEMORY=${GUIX_TEST_MEMORY:-2500m}
fails=0

GUIX=1.5.0
# The key that signs Guix's releases, as GNU's keyring of those who may upload
# there names it.
GUIX_KEY=A28BF40C3E551372662D14F741AAE7DCCA3D8351
HELLO_OLD=2.12.2

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	docker rm -f pbtest-guix >/dev/null 2>&1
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
await() {
	n=0
	while [ $n -lt 900 ]; do
		said=$(page "$1")
		if echo "$said" | grep -q "<span class=\"label [a-z]*\">$2</span>"; then return 0; fi
		# A run that failed does not come back.
		if echo "$said" | grep -q '<span class="label [a-z]*">failed</span>'; then return 1; fi
		sleep 2
		n=$((n + 1))
	done
	return 1
}
listed() { page "/devices/$1?q=$(echo "$2" | cut -d' ' -f1)" | grep -c "<strong>$2</strong>" | sed 's/^[1-9][0-9]*$/yes/'; }

docker image inspect ubuntu:noble >/dev/null 2>&1 || docker pull -q ubuntu:noble >/dev/null || { echo "CANNOT RUN: the image ubuntu:noble is not available"; exit 3; }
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

echo "1. Guix $GUIX on Ubuntu, with hello $HELLO_OLD in a person's profile"
# Without Docker's seccomp filter: guix-daemon sets the personality of what it builds,
# and the profile itself is always built here, which the filter refuses.
docker run -d --name pbtest-guix --hostname pbtest-guix --network host --memory "$MEMORY" --memory-swap "$MEMORY" --security-opt seccomp=unconfined \
	-v "$PB":/patchbreech:ro ubuntu:noble sleep 14400 >/dev/null
inside() { docker exec pbtest-guix sh -c "$1"; }
alice() { docker exec -u alice -e HOME=/home/alice -e USER=alice pbtest-guix sh -c "$1"; }
inside 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -qq -y ca-certificates curl gpgv netbase xz-utils >/dev/null && useradd -m alice' ||
	{ echo "CANNOT RUN: curl, gpgv, netbase and xz could not be installed from the Ubuntu archive"; exit 3; }
# The binary installation of Guix's manual, with the daemon started by hand: a
# container has no init system, and builds run without a chroot of their own.
inside "cd /tmp && curl -fsSL --max-time 900 -O https://ftp.gnu.org/gnu/guix/guix-binary-$GUIX.x86_64-linux.tar.xz -O https://ftp.gnu.org/gnu/guix/guix-binary-$GUIX.x86_64-linux.tar.xz.sig -O https://ftp.gnu.org/gnu/gnu-keyring.gpg &&
	gpgv --keyring ./gnu-keyring.gpg --status-fd 1 guix-binary-$GUIX.x86_64-linux.tar.xz.sig guix-binary-$GUIX.x86_64-linux.tar.xz 2>/dev/null | grep -q 'VALIDSIG $GUIX_KEY'" ||
	{ echo "CANNOT RUN: Guix $GUIX could not be fetched, or its signature did not hold"; exit 3; }
inside "cd /tmp && tar --warning=no-timestamp -xf guix-binary-$GUIX.x86_64-linux.tar.xz -C / && rm guix-binary-* gnu-keyring.gpg &&
	mkdir -p /root/.config/guix && ln -sf /var/guix/profiles/per-user/root/current-guix /root/.config/guix/current &&
	groupadd --system guixbuild && for i in 1 2 3 4; do useradd -g guixbuild -G guixbuild -d /var/empty -s /usr/sbin/nologin --system guixbuilder\$i; done &&
	ln -s /var/guix/profiles/per-user/root/current-guix/bin/guix /usr/local/bin/guix" ||
	{ echo "CANNOT RUN: Guix $GUIX could not be unpacked"; exit 3; }
# Guix names ports as /etc/services does (netbase), and finds the certificates of
# the substitute servers where SSL_CERT_DIR says.
docker exec -d -e SSL_CERT_DIR=/etc/ssl/certs pbtest-guix /var/guix/profiles/per-user/root/current-guix/bin/guix-daemon --build-users-group=guixbuild --disable-chroot
sleep 3
inside 'for k in ci.guix.gnu.org bordeaux.guix.gnu.org; do guix archive --authorize </var/guix/profiles/per-user/root/current-guix/share/guix/$k.pub; done' ||
	{ echo "CANNOT RUN: the substitute servers' keys could not be authorized"; exit 3; }
alice "guix package -i hello >/tmp/install.log 2>&1; ~/.guix-profile/bin/hello --version | head -1" | grep -q "$HELLO_OLD" ||
	{ alice 'tail -5 /tmp/install.log'; echo "CANNOT RUN: hello $HELLO_OLD could not be put into the profile"; exit 3; }
alice 'timeout 5400 guix pull >/tmp/pull.log 2>&1' || { tail -5 /tmp/pull.log 2>/dev/null; alice 'tail -5 /tmp/pull.log'; echo "CANNOT RUN: guix pull did not finish"; exit 3; }

echo "2. the machine joins, and the newer hello is listed"
inside "echo $TOKEN >/enroll-token"
docker exec -d pbtest-guix /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2 --allow-software
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 60 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)">pbtest-guix<.*/\1/p' | head -1)
	sleep 2
	n=$((n + 1))
done
check "the machine is listed" "${#DEV}" 12
JOB=$(post /devices/$DEV/act -d do=check)
await "$JOB" done
n=0
while [ $n -lt 300 ] && [ "$(listed "$DEV" 'hello (alice)')" != yes ]; do sleep 2; n=$((n + 1)); done
check "hello is listed as alice's" "$(listed "$DEV" 'hello (alice)')" yes

echo "3. a job updates it"
JOB=$(post /jobs -d "title=hello" -d "device=$DEV" -d mode=match --data-urlencode "match=hello (alice)" -d when=now -d reboot=never)
await "$JOB" done
ended=$?
check "the job finished" "$ended" 0
[ "$ended" = 0 ] || page "$JOB" | sed 's/<[^>]*>/ /g' | tr -s ' \t' ' ' | grep -A4 -m3 -F 'hello' | cut -c1-400
check "hello is newer" "$(alice '~/.guix-profile/bin/hello --version | head -1' | grep -c "$HELLO_OLD")" 0
check "nothing of alice's belongs to root" "$(inside 'find /home/alice -user root | wc -l')" 0

echo
[ $fails -eq 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
