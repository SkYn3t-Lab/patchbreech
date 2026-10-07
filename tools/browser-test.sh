#!/bin/sh
# Run the checks that need a real browser.
#
#   sh tools/browser-test.sh <user@machine> <ssh key> <python with Playwright> [folder for pictures]
#
# Builds the current source, starts tools/demo.sh on another machine's
# loopback address (a throwaway portal with made-up devices and accounts),
# reaches it through an SSH tunnel, drives a browser against it, then stops
# the portal and the tunnel and removes what it put on the machine.
set -eu
HOST=${1:?usage: browser-test.sh <user@machine> <ssh key> <python with Playwright> [folder]}
KEY=${2:?ssh key}
PY=${3:?python with Playwright}
HERE=$(cd "$(dirname "$0")/.." && pwd)
TMP=$(mktemp -d)
OUT=${4:-$TMP}
mkdir -p "$OUT"
S="ssh -i $KEY -o ConnectTimeout=8 -o BatchMode=yes"
finish() {
	P=$(ss -ltnpH 'sport = :18493' 2>/dev/null | sed -n 's/.*pid=\([0-9]*\).*/\1/p' | head -1)
	[ -n "$P" ] && kill "$P" 2>/dev/null
	[ -n "${PID:-}" ] && $S "$HOST" "kill $PID 2>/dev/null; rm -rf '$DIR' /tmp/pb-browser /tmp/pb-browser.sh" || true
	rm -rf "$TMP"
}
trap finish EXIT

(cd "$HERE" && CGO_ENABLED=0 go build -o "$TMP/patchbreech" ./cmd/patchbreech)
scp -q -i "$KEY" -o ConnectTimeout=8 "$TMP/patchbreech" "$HOST":/tmp/pb-browser
scp -q -i "$KEY" -o ConnectTimeout=8 "$HERE/tools/demo.sh" "$HOST":/tmp/pb-browser.sh
$S "$HOST" 'chmod +x /tmp/pb-browser; setsid sh /tmp/pb-browser.sh /tmp/pb-browser 127.0.0.1:18492 </dev/null 2>&1' >"$TMP/demo.out"
PID=$(sed -n 's/^portal: .* pid \([0-9]*\)$/\1/p' "$TMP/demo.out")
TOKEN=$(sed -n 's/^administrator token file: //p' "$TMP/demo.out")
DIR=$(dirname "$(dirname "$TOKEN")")
[ -n "$PID" ] && [ -n "$TOKEN" ] || { echo "the demo portal did not start:"; cat "$TMP/demo.out"; exit 1; }
$S -f -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18493:127.0.0.1:18492 "$HOST"
rc=0
for t in "$HERE"/tools/browser-*.py; do
	echo "== $(basename "$t" .py)"
	"$PY" "$t" http://127.0.0.1:18493 "$OUT" || rc=1
done
exit $rc
