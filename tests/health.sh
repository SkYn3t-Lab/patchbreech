#!/bin/sh
# Checks that --health-check tells a live scheduler from a dead one.
#
#   sh tests/health.sh /path/to/patchbreech
set -u
PB=${1:?usage: health.sh /path/to/patchbreech}
f=$(mktemp)
trap 'rm -f "$f"' EXIT
now=$(date +%s)
fails=0

expect() { # description, wanted exit status, heartbeat line
	printf '%s\n' "$3" >"$f"
	PATCHBREECH_HEARTBEAT=$f "$PB" --health-check >/dev/null
	got=$?
	if [ "$got" = "$2" ]; then echo "  ok    $1"; else echo "  FAIL  $1: exit $got, want $2"; fails=$((fails + 1)); fi
}

expect "waiting, run still ahead"           0 "$now idle $((now + 3600))"
expect "waiting, but silent for 5 minutes"  1 "$((now - 300)) idle $((now + 3600))"
expect "run was due 5 minutes ago"          1 "$now idle $((now - 300))"
expect "updating, last sign 5 minutes ago"  0 "$((now - 300)) running $((now - 300))"
expect "updating, silent for 20 minutes"    1 "$((now - 1200)) running $((now - 1200))"
expect "unreadable heartbeat"               1 "garbage"
rm -f "$f"
PATCHBREECH_HEARTBEAT=$f "$PB" --health-check >/dev/null
[ $? = 1 ] && echo "  ok    no heartbeat file" || { echo "  FAIL  no heartbeat file"; fails=$((fails + 1)); }

[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
