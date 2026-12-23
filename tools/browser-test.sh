#!/bin/sh
# Run the checks that need a real browser.
#
#   sh tools/browser-test.sh <user@machine> <ssh key> <python with Playwright> [folder for pictures]
#
# Builds the current source, starts tools/demo.sh on another machine's
# loopback address (a throwaway portal with made-up devices and accounts),
# reaches it through an SSH tunnel, drives a browser against it, then stops
# the portal and the tunnel and removes what it put on the machine.
#
# Two runs at once do not disturb each other: each puts its files under a
# name of its own. They do need different ports: PB_BROWSER_PORT is the
# port on the other machine (18492 unless set) and the one after it is used
# here for the tunnel. The one after that is a stand-in identity provider's,
# on the other machine and here alike, for the check of single sign-on.
set -eu
HOST=${1:?usage: browser-test.sh <user@machine> <ssh key> <python with Playwright> [folder]}
KEY=${2:?ssh key}
PY=${3:?python with Playwright}
HERE=$(cd "$(dirname "$0")/.." && pwd)
TMP=$(mktemp -d)
OUT=${4:-$TMP}
mkdir -p "$OUT"
S="ssh -i $KEY -o ControlPath=none -o ConnectTimeout=8 -o BatchMode=yes"
PORT=${PB_BROWSER_PORT:-18492}
NEAR=$((PORT + 1))
IDP=$((PORT + 2))
BIN=/tmp/pb-browser-$$
# The portal keeps its state in PostgreSQL: the other machine needs a server
# the demo may make a database on, named in PATCHBREECH_TEST_DATABASE as
# that machine reaches it (tests/database.sh). The database goes with the rest.
: "${PATCHBREECH_TEST_DATABASE:?set it to a PostgreSQL server on that machine that the demo may make a database on}"
MADE=""
finish() {
	P=$(ss -ltnpH "sport = :$NEAR" 2>/dev/null | sed -n 's/.*pid=\([0-9]*\).*/\1/p' | head -1)
	[ -n "$P" ] && kill "$P" 2>/dev/null
	[ -n "${IDPPID:-}" ] && $S "$HOST" "kill $IDPPID 2>/dev/null" || true
	[ -n "${PID:-}" ] && $S "$HOST" "kill $PID 2>/dev/null; sleep 1; [ -z '$MADE' ] || PATCHBREECH_TEST_DATABASE=\$(cat $BIN.server) $BIN portal test-database drop '$MADE'; rm -rf '$DIR'" || true
	$S "$HOST" "rm -rf $BIN $BIN.sh $BIN.server $BIN.test $BIN.secrets" || true
	rm -rf "$TMP"
}
trap finish EXIT

(cd "$HERE" && CGO_ENABLED=0 go build -o "$TMP/patchbreech" ./cmd/patchbreech)
scp -q -i "$KEY" -o ControlPath=none -o ConnectTimeout=8 "$TMP/patchbreech" "$HOST":$BIN
scp -q -i "$KEY" -o ControlPath=none -o ConnectTimeout=8 "$HERE/tools/demo.sh" "$HOST":$BIN.sh
# The stand-in identity provider is part of the unit tests, so that the two
# kinds of test meet the same one. It writes the client secret it expects to
# a file in a folder of secrets, which the portal is started with.
(cd "$HERE" && CGO_ENABLED=0 go test -c -o "$TMP/patchbreech.test" ./cmd/patchbreech)
scp -q -i "$KEY" -o ControlPath=none -o ConnectTimeout=8 "$TMP/patchbreech.test" "$HOST":$BIN.test
# The folder is made before the "&" and not joined to it with "&&": the two
# together would run in a shell of their own that keeps the connection's
# output open, and ssh would wait for the stand-in to end.
IDPPID=$($S "$HOST" "mkdir -m 700 $BIN.secrets || exit 1; PB_SSO_STANDIN_PORT=$IDP PB_SSO_STANDIN_SECRET=$BIN.secrets/standin-secret setsid $BIN.test -test.run '^TestSSOStandIn\$' </dev/null >/dev/null 2>&1 & echo \$!")
$S "$HOST" "for i in 1 2 3 4 5 6 7 8 9 10; do [ -s $BIN.secrets/standin-secret ] && exit 0; sleep 1; done; exit 1" || { echo "the stand-in identity provider did not start on port $IDP of that machine"; exit 1; }
# The server's address holds a password: it travels as a file only its
# owner can read, not on a command line.
(
	umask 077
	printf '%s\n' "$PATCHBREECH_TEST_DATABASE" >"$TMP/server"
)
scp -q -p -i "$KEY" -o ControlPath=none -o ConnectTimeout=8 "$TMP/server" "$HOST":$BIN.server
$S "$HOST" "chmod +x $BIN; PATCHBREECH_SSO_SECRETS=$BIN.secrets PATCHBREECH_TEST_DATABASE=\$(cat $BIN.server) setsid sh $BIN.sh $BIN 127.0.0.1:$PORT </dev/null 2>&1" >"$TMP/demo.out"
PID=$(sed -n 's/^portal: .* pid \([0-9]*\)$/\1/p' "$TMP/demo.out")
MADE=$(sed -n 's/^database: \(pbt_[0-9a-f]*\) .*/\1/p' "$TMP/demo.out")
TOKEN=$(sed -n 's/^administrator token file: //p' "$TMP/demo.out")
DIR=$(dirname "$(dirname "$TOKEN")")
[ -n "$PID" ] && [ -n "$TOKEN" ] || { echo "the demo portal did not start:"; cat "$TMP/demo.out"; exit 1; }
$S -f -N -o ExitOnForwardFailure=yes -L 127.0.0.1:$NEAR:127.0.0.1:$PORT -L 127.0.0.1:$IDP:127.0.0.1:$IDP "$HOST"
export PB_SSO_PROVIDER=http://127.0.0.1:$IDP
rc=0
for t in "$HERE"/tools/browser-*.py; do
	# PB_BROWSER_ONLY names the checks to run, such as "keys roles"; without it, all.
	case " ${PB_BROWSER_ONLY:-$(basename "$t" .py | sed s/browser-//)} " in *" $(basename "$t" .py | sed s/browser-//) "*) ;; *) continue ;; esac
	echo "== $(basename "$t" .py)"
	"$PY" "$t" http://127.0.0.1:$NEAR "$OUT" || rc=1
done
exit $rc
