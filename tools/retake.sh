#!/bin/sh
# Retake every picture in the README and rebuild the tour, in one go.
#
#   sh tools/retake.sh <user@machine> <ssh key> <playwright python> <pillow python>
#
# Builds the current source, starts tools/demo.sh on another machine's
# loopback address (a throwaway portal with made-up devices), reaches it
# through an SSH tunnel so that no address of yours appears on the Logs
# page, photographs the pages, joins them, then stops the portal and the
# tunnel and removes what it put on the machine.
set -eu
HOST=${1:?usage: retake.sh <user@machine> <ssh key> <playwright python> <pillow python>}
KEY=${2:?ssh key}
SHOTS=${3:?python with Playwright}
JOIN=${4:?python with Pillow}
HERE=$(cd "$(dirname "$0")/.." && pwd)
TMP=$(mktemp -d)
S="ssh -i $KEY -o ConnectTimeout=8 -o BatchMode=yes"
finish() {
	P=$(ss -ltnpH 'sport = :18491' 2>/dev/null | sed -n 's/.*pid=\([0-9]*\).*/\1/p' | head -1)
	[ -n "$P" ] && kill "$P" 2>/dev/null
	[ -n "${PID:-}" ] && $S "$HOST" "kill $PID 2>/dev/null; rm -rf '$DIR' /tmp/pb-demo /tmp/pb-demo.sh" || true
	rm -rf "$TMP"
}
trap finish EXIT

(cd "$HERE" && CGO_ENABLED=0 go build -o "$TMP/patchbreech" ./cmd/patchbreech)
scp -q -i "$KEY" -o ConnectTimeout=8 "$TMP/patchbreech" "$HOST":/tmp/pb-demo
scp -q -i "$KEY" -o ConnectTimeout=8 "$HERE/tools/demo.sh" "$HOST":/tmp/pb-demo.sh
$S "$HOST" 'chmod +x /tmp/pb-demo; PB_DEMO_ROLES=1 setsid sh /tmp/pb-demo.sh /tmp/pb-demo 127.0.0.1:18490 </dev/null 2>&1' >"$TMP/demo.out"
PID=$(sed -n 's/^portal: .* pid \([0-9]*\)$/\1/p' "$TMP/demo.out")
TOKEN=$(sed -n 's/^administrator token file: //p' "$TMP/demo.out")
DIR=$(dirname "$(dirname "$TOKEN")")
DONE=$(sed -n 's|^a finished job: http://[^/]*\(/jobs/.*\)$|\1|p' "$TMP/demo.out")
ROLL=$(sed -n 's|^a roll-out under way: http://[^/]*\(/jobs/.*\)$|\1|p' "$TMP/demo.out")
POLICY=$(sed -n 's|^a policy: http://[^/]*\(/jobs/.*\)$|\1|p' "$TMP/demo.out")
[ -n "$PID" ] && [ -n "$DONE" ] && [ -n "$ROLL" ] && [ -n "$POLICY" ] || { echo "the demo portal did not start:"; cat "$TMP/demo.out"; exit 1; }
scp -q -i "$KEY" -o ConnectTimeout=8 "$HOST":"$TOKEN" "$TMP/token"
$S -f -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18491:127.0.0.1:18490 "$HOST"
# PB_SHOT_SIZE=390x844 PB_SHOT_DIR=/some/folder photographs at that size into
# that folder instead, to check a narrow screen: the README's pictures and
# the tour are left alone, and every page is listed with whether it fits.
if [ -n "${PB_SHOT_SIZE:-}" ]; then
	mkdir -p "${PB_SHOT_DIR:?PB_SHOT_DIR is needed with PB_SHOT_SIZE}"
	"$SHOTS" "$HERE/tools/readme-shots.py" http://127.0.0.1:18491 "$TMP/token" "$PB_SHOT_DIR" "$DONE" "$ROLL" "$POLICY"
	exit 0
fi
"$SHOTS" "$HERE/tools/readme-shots.py" http://127.0.0.1:18491 "$TMP/token" "$HERE/assets/screens" "$DONE" "$ROLL" "$POLICY" | grep -v ': fits' || true
"$JOIN" "$HERE/tools/make-tour.py"
