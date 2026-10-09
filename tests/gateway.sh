#!/bin/sh
# End-to-end test of the gateway on one machine.
#
#   sh tests/gateway.sh /path/to/patchbreech
#
# Starts gateways on loopback ports with throwaway cache directories and
# checks that a package file is downloaded once and then served from the
# cache unchanged, that indexes are never kept, that encrypted connections
# pass through, that everything that should be refused is refused, and that
# an agent reaches a portal through the gateway. Needs openssl, and apt (to name a real
# package file and its published checksum) and a way out to the internet.
# Nothing on this machine is installed or changed.
set -u
PB=${1:?usage: gateway.sh /path/to/patchbreech}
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
PORT=${GATEWAY_TEST_PORT:-18481}
GW=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
PIDS=""
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 30 "$@"; }
cache() { curl -s -o "$2" -D - --max-time 60 -x "$1" "$3" | tr -d '\r' | sed -n 's/^X-Cache: //p'; }
count() { curl -s --max-time 5 "$1/status" | sed -n "s/.*\"$2\":\([0-9]*\).*/\1/p"; }
up() { # address
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code "$1/status")" = 200 ] && return
		sleep 0.3
	done
}
answers() { # curl arguments for a page: waits until it is served
	for _ in $(seq 1 50); do
		[ "$(code "$@")" = 200 ] && return
		sleep 0.2
	done
}
finish() {
	for p in $PIDS; do kill "$p" 2>/dev/null; done
	pb_databases_drop
	if [ -n "${SMALL:-}" ]; then
		wait 2>/dev/null
		sudo -n umount "$DIR/small"
	fi
	rm -rf "$DIR"
}
trap finish EXIT

# A real package file, with the checksum its repository publishes for it.
LINE=$(cd "$DIR" && apt-get --print-uris download hello 2>/dev/null | head -1)
DEB=$(echo "$LINE" | cut -d"'" -f2 | sed "s#^http://[a-z.]*archive.ubuntu.com/ubuntu#$REPO#; s#^http://security.ubuntu.com/ubuntu#$REPO#")
KIND=$(echo "$LINE" | sed -n 's/.* \(SHA[0-9]*\):[0-9a-f]*.*/\1/p' | tr 'A-Z' 'a-z')
WANT=$(echo "$LINE" | sed -n 's/.* SHA[0-9]*:\([0-9a-f]*\).*/\1/p')
sum() { "${KIND}sum" <"$1" | cut -d' ' -f1; }
case "$DEB" in
http://*) ;;
*)
	echo "skipped: this machine's repository is not plain HTTP, so there is nothing a proxy could keep ($DEB)"
	exit 0
	;;
esac
INDEX=$(echo "$DEB" | sed 's|/pool/.*|/dists/|')

"$PB" gateway --listen 127.0.0.1:$PORT --cache "$DIR/cache" >"$DIR/gateway.log" 2>&1 &
PIDS="$PIDS $!"
up $GW

echo "1. package files are downloaded once"
check "the cache directory is private" "$(stat -c %a "$DIR/cache")" 700
check "the first request goes to the repository" "$(cache $GW "$DIR/one.deb" "$DEB")" MISS
check "the second is served from the cache" "$(cache $GW "$DIR/two.deb" "$DEB")" HIT
check "the first copy has the published checksum" "$(sum "$DIR/one.deb")" "$WANT"
check "the cached copy has the published checksum" "$(sum "$DIR/two.deb")" "$WANT"
check "an index is passed through, never kept" "$(cache $GW /dev/null "$INDEX")" PASS
check "one file is held" "$(count $GW cache_files)" 1
check "one request was served from the cache" "$(count $GW served_from_cache)" 1
check "no half-downloaded file is left behind" "$(find "$DIR/cache" -name 'incoming-*' | wc -l)" 0

echo "2. encrypted connections pass through"
check "an HTTPS site is reached through the gateway" "$(code -x $GW https://example.com/)" 200
check "the tunnel was counted" "$(count $GW tunnels)" 1
# This machine's own apt is set to the archive, so this step needs the
# archive itself: with a mirror standing in, it is said to be left out.
if [ "$REPO" = http://archive.ubuntu.com/ubuntu ]; then
	check "apt itself downloads through the gateway" "$(cd "$DIR" && apt-get -q -o Acquire::http::Proxy=$GW download hello >/dev/null 2>&1; sum "$DIR"/hello_*.deb)" "$WANT"
	check "and was served from the cache" "$(count $GW served_from_cache)" 2
else
	echo "  not run  apt itself downloading through the gateway: this machine's apt is set to the archive, which does not answer"
fi

echo "2b. a repository reached over HTTPS, through the mirror"
SECURE=$(echo "$DEB" | sed 's|^http://|https://|')
if curl -s -o "$DIR/direct.deb" --max-time 60 "$SECURE" && [ "$(sum "$DIR/direct.deb")" = "$WANT" ]; then
	MIRROR=$GW/mirror/$(echo "$DEB" | sed 's|^http://||')
	check "the first request is fetched over HTTPS and kept" "$(curl -s -o "$DIR/m1.deb" -D - --max-time 60 "$MIRROR" | tr -d '\r' | sed -n 's/^X-Cache: //p')" MISS
	check "the second is served from the cache" "$(curl -s -o "$DIR/m2.deb" -D - --max-time 60 "$MIRROR" | tr -d '\r' | sed -n 's/^X-Cache: //p')" HIT
	check "both copies have the published checksum" "$(sum "$DIR/m1.deb")$(sum "$DIR/m2.deb")" "$WANT$WANT"
	check "an index through the mirror is never kept" "$(curl -s -o /dev/null -D - --max-time 60 "$GW/mirror/$(echo "$INDEX" | sed 's|^http://||')" | tr -d '\r' | sed -n 's/^X-Cache: //p')" PASS
	check "the mirror will not reach a private address" "$(code "$GW/mirror/10.0.0.1/x.deb")" 403
	check "or this machine" "$(code "$GW/mirror/localhost/x.deb")" 403
	check "or take a port or a login in the host" "$(code "$GW/mirror/example.com:22/x")$(code "$GW/mirror/user@example.com/x")" 400400
	check "or be written to" "$(code -X POST -d x "$GW/mirror/example.com/x")" 400
	check "a request with a login is passed on but never kept" "$(curl -s -o /dev/null -D - --max-time 60 -H 'Authorization: Basic eDp5' "$MIRROR" | tr -d '\r' | sed -n 's/^X-Cache: //p')" PASS
else
	echo "  skipped: this machine's repository does not answer over HTTPS"
fi

echo "3. what must be refused"
check "this machine itself" "$(code -x $GW http://127.0.0.1:$PORT/status)" 403
check "this machine by name" "$(code -x $GW http://localhost:$PORT/status)" 403
check "a private address" "$(code -x $GW http://10.0.0.1/)" 403
check "a link-local address" "$(code -x $GW http://169.254.169.254/latest/meta-data/)" 403
check "a tunnel to this machine" "$(curl -s -o /dev/null -w '%{http_connect}' --max-time 10 -x $GW https://127.0.0.1/)" 403
check "a tunnel to a port other than HTTPS" "$(curl -s -o /dev/null -w '%{http_connect}' --max-time 10 -p -x $GW http://example.com:22/)" 403
check "a request that is not a proxy request" "$(code $GW/anything)" 400

echo "4. limits on who and where"
"$PB" gateway --listen 127.0.0.1:$((PORT + 1)) --cache "$DIR/cache2" --clients 192.0.2.0/24 >"$DIR/gateway2.log" 2>&1 &
PIDS="$PIDS $!"
"$PB" gateway --listen 127.0.0.1:$((PORT + 2)) --cache "$DIR/cache3" --allow example.com >"$DIR/gateway3.log" 2>&1 &
PIDS="$PIDS $!"
up http://127.0.0.1:$((PORT + 1))
up http://127.0.0.1:$((PORT + 2))
check "an address outside the client networks is turned away" "$(code -x http://127.0.0.1:$((PORT + 1)) "$DEB")" 403
check "a destination off the list is refused" "$(code -x http://127.0.0.1:$((PORT + 2)) "$DEB")" 403
check "a destination on the list is reached" "$(code -x http://127.0.0.1:$((PORT + 2)) https://example.com/)" 200
check "a bad client network stops the gateway starting" "$("$PB" gateway --clients nonsense >/dev/null 2>&1; echo $?)" 1

echo "5. the cache keeps to its limit"
"$PB" gateway --listen 127.0.0.1:$((PORT + 3)) --cache "$DIR/cache4" --cache-size 0 >"$DIR/gateway4.log" 2>&1 &
PIDS="$PIDS $!"
up http://127.0.0.1:$((PORT + 3))
check "a file is still delivered whole" "$(cache http://127.0.0.1:$((PORT + 3)) "$DIR/three.deb" "$DEB"; sum "$DIR/three.deb")" "MISS
$WANT"
check "and is not held past the limit" "$(count http://127.0.0.1:$((PORT + 3)) cache_files)" 0

echo "5b. the cache's disk is full"
SMALL=""
if sudo -n true 2>/dev/null && mkdir "$DIR/small" && sudo -n mount -t tmpfs -o size=64k,mode=1777 tmpfs "$DIR/small"; then
	SMALL=yes
	dd if=/dev/zero of="$DIR/small/fill" bs=4k 2>/dev/null
	"$PB" gateway --listen 127.0.0.1:$((PORT + 8)) --cache "$DIR/small/cache" >"$DIR/gateway5.log" 2>&1 &
	PIDS="$PIDS $!"
	up http://127.0.0.1:$((PORT + 8))
	check "a file is still delivered whole" "$(cache http://127.0.0.1:$((PORT + 8)) "$DIR/four.deb" "$DEB"; sum "$DIR/four.deb")" "MISS
$WANT"
	check "and again, from the repository, because it could not be kept" "$(cache http://127.0.0.1:$((PORT + 8)) "$DIR/five.deb" "$DEB"; sum "$DIR/five.deb")" "MISS
$WANT"
	check "nothing is held" "$(count http://127.0.0.1:$((PORT + 8)) cache_files)" 0
	check "no half-downloaded file is left behind" "$(find "$DIR/small/cache" -name 'incoming-*' | wc -l)" 0
	check "the gateway says of each that it was delivered and could not be kept" "$(grep -c 'A file was delivered and could not be kept for the next request' "$DIR/gateway5.log")" 2
	check "the gateway says, once, that its log files cannot be written" "$(grep -c 'Log lines cannot be written to their files' "$DIR/gateway5.log")" 1
else
	echo "  not run  a cache on a full disk: this user cannot mount a small disk with sudo here"
fi

echo "6. an agent reaches a portal through the gateway"
PP=$((PORT + 4))
"$PB" portal --listen 127.0.0.1:$PP --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PIDS="$PIDS $!"
"$PB" gateway --listen 127.0.0.1:$((PORT + 5)) --cache "$DIR/cache5" --portal http://127.0.0.1:$PP >"$DIR/gateway5.log" 2>&1 &
PIDS="$PIDS $!"
up http://127.0.0.1:$((PORT + 5))
answers http://127.0.0.1:$PP/login
JAR=$DIR/cookies
curl -s -o /dev/null -c "$JAR" --max-time 10 --data-urlencode "token@$DIR/data/admin-token" http://127.0.0.1:$PP/login
CSRF=$(curl -s -b "$JAR" http://127.0.0.1:$PP/add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" http://127.0.0.1:$PP/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
echo "$TOKEN" | "$PB" agent --portal http://127.0.0.1:$PP --proxy http://127.0.0.1:$((PORT + 5)) --state "$DIR/agent.json" --enroll-file - --once >"$DIR/agent.log" 2>&1
check "the agent joined and reported" "$?" 0
check "the portal lists it" "$(curl -s -b "$JAR" http://127.0.0.1:$PP/ | grep -c ">$(hostname)</a>")" 1
check "its traffic went through the gateway" "$([ "$(count http://127.0.0.1:$((PORT + 5)) passed_through)" -ge 2 ] && echo yes)" yes
check "another port on the portal's machine is still refused" "$(code -x http://127.0.0.1:$((PORT + 5)) http://127.0.0.1:$PORT/status)" 403
check "a gateway address that is not one stops the agent" "$("$PB" agent --portal http://127.0.0.1:$PP --proxy nonsense --state "$DIR/agent.json" --once >/dev/null 2>&1; echo $?)" 1

echo "7. a tunnel to the portal's address carries only the portal"
kill $(echo "$PIDS" | tr ' ' '\n' | tail -2) 2>/dev/null
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost -addext subjectAltName=DNS:localhost \
	-keyout "$DIR/key.pem" -out "$DIR/cert.pem" >/dev/null 2>&1
TP=$((PORT + 6))
TG=http://127.0.0.1:$((PORT + 7))
pb_database # the second portal's
"$PB" portal --listen 127.0.0.1:$TP --data "$DIR/data2" --tls-cert "$DIR/cert.pem" --tls-key "$DIR/key.pem" >"$DIR/portal2.log" 2>&1 &
PIDS="$PIDS $!"
"$PB" gateway --listen 127.0.0.1:$((PORT + 7)) --cache "$DIR/cache6" --portal https://localhost:$TP >"$DIR/gateway6.log" 2>&1 &
PIDS="$PIDS $!"
up $TG
answers --cacert "$DIR/cert.pem" https://localhost:$TP/login
check "the portal is reached by its own name" "$(code --cacert "$DIR/cert.pem" -x $TG https://localhost:$TP/login)" 200
check "another site's name through the same tunnel is cut off" "$(code -k -x $TG --connect-to other.example:$TP:localhost:$TP https://other.example:$TP/login)" 000
check "and counted as refused" "$(count $TG refused)" 1
check "something that is not an encrypted connection is cut off too" "$(code -p -x $TG http://localhost:$TP/login)" 000

echo
if [ "$fails" -eq 0 ]; then echo "PASS"; else
	echo "$fails FAILED"
	exit 1
fi
