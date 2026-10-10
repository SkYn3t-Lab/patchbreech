#!/bin/sh
# What a fleet of a given size costs a portal, measured. It is a measurement
# and not a pass-or-fail test, unless limits are given.
#
#   sh tests/scale.sh /path/to/patchbreech [devices]
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), fills it
# with that many made-up devices (2000 unless said), each reporting 300
# pending updates and 1500 installed packages (tests/fleet.py), and prints:
#
#   1. how long loading took and how many reports a second that is
#   2. how much memory the portal holds, how big the database is and how
#      many rows its largest tables have
#   3. how long every page, spreadsheet and API answer takes, slowest first
#   4. how long a device's own calls take while pages are being read
#   5. how long the portal takes to start again with all of it
#
# and, last, what the same would come to for a million devices if each
# number grew in step with the fleet, which is arithmetic and not a
# measurement: it says what to expect, and the next size up says whether
# it holds.
#
# SCALE_TEST_HEAP, when set, names a file: the portal is started with Go's
# profiler on a loopback port of its own, and what it holds in memory once
# the fleet is loaded is written there, and to the same name with .pages
# after every page was read. "go tool pprof -top <file>" then says what
# the memory is spent on.
#
# FLEET_VARIANTS, when set, has the devices share that many sets of
# versions (tests/fleet.py); without it each has its own, which is the
# most a fleet can cost and more than a real one does.
#
# SCALE_TEST_UNDER, when set, is put in front of the command that starts
# the portal, and of nothing else: "systemd-run --user --scope -q -p
# MemoryMax=1000M" runs the portal, alone, under a memory limit of its own.
#
# SCALE_TEST_PAGE_MS and SCALE_TEST_START_S, when set, make it fail if a
# page (the Software pages aside) or the start takes longer. Without them
# its exit status says only whether the measuring itself worked.
#
# Loading goes through the portal's own API, as agents report, at about
# seven devices a second on a small machine: 2000 devices take under five
# minutes, 10000 about twenty-three. Needs python3. Installs nothing.
set -u
PB=${1:?usage: scale.sh /path/to/patchbreech [devices]}
DEVICES=${2:-2000}
. "$(dirname "$0")/database.sh"
pb_database
command -v python3 >/dev/null 2>&1 || { echo "CANNOT RUN: python3 is needed to load the portal and time its pages"; exit 3; }
HERE=$(cd "$(dirname "$0")" && pwd)
PORT=${SCALE_TEST_PORT:-18515}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
SOFTWARE="software,software search,software kind,software device,software.csv,api software"
fails=0

fleet() { python3 -I "$HERE/fleet.py" "$@"; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$@"; }
# rss prints the memory the portal holds, in megabytes.
rss() { echo $(($(ps -o rss= -p "$PID" 2>/dev/null | tr -d ' ') / 1024)); }
finish() {
	kill "$PID" 2>/dev/null
	wait "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
# start starts the portal and prints how many seconds it took to answer.
start() {
	began=$(date +%s)
	PATCHBREECH_PROFILE=${SCALE_TEST_HEAP:+127.0.0.1:$((PORT + 9))} ${SCALE_TEST_UNDER:-} "$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	while [ "$(code $URL/login)" != 200 ]; do
		kill -0 "$PID" 2>/dev/null || return 1
		[ $(($(date +%s) - began)) -gt 3600 ] && return 1
		sleep 0.5
	done
	STARTED=$(($(date +%s) - began))
}
trap finish EXIT
start || { echo "CANNOT RUN: the portal did not start: $(tail -1 "$DIR/portal.out")"; exit 3; }
EMPTY=$(rss)
# A portal under a memory limit says so as it starts.
UNDER=$(sed -n 's/.*memory limit.*limit_mb=\([0-9]*\).*/\1/p' "$DIR/portal.out" | head -1)
[ -n "$UNDER" ] && echo "the portal runs under a memory limit of $UNDER MB, and says it heeds it"

if [ -n "${FLEET_VARIANTS:-}" ]; then
	echo "1. loading $DEVICES devices, sharing $FLEET_VARIANTS sets of versions between them"
else
	echo "1. loading $DEVICES devices, each with versions of its own"
fi
began=$(date +%s)
if ! fleet load $URL "$DIR/data" "$DEVICES" "$DIR/state" >"$DIR/load" 2>&1; then
	echo "  FAIL  the portal could not be filled with $DEVICES devices: $(tail -2 "$DIR/load" | tr '\n' ' ')"
	echo "        the portal's last words: $(tail -1 "$DIR/portal.out" | cut -c1-300)"
	# What went wrong was said earlier than the last line: every warning
	# and error that is not the line about a request, the newest last.
	echo "        what the portal said was wrong:"
	grep -a -E 'level=(warn|error|fatal)' "$DIR/portal.out" | grep -a -v 'msg="\?Request' | tail -12 | cut -c1-400 | sed 's/^/          /'
	exit 1
fi
LOAD=$(($(date +%s) - began))
[ "$LOAD" -gt 0 ] || LOAD=1
sed 's/^/        /' "$DIR/load"
echo "        $DEVICES devices in $LOAD seconds: $((DEVICES / LOAD)) reports a second"

echo "2. what the portal and its database hold"
FULL=$(rss)
SIZE=$("$PB" portal test-database size "$PATCHBREECH_DATABASE" 2>&1)
MB=$(echo "$SIZE" | sed -n 's/^megabytes \([0-9]*\).*/\1/p')
if [ -z "$MB" ]; then
	echo "  FAIL  the database's size could not be read: $SIZE"
	fails=$((fails + 1))
	MB=0
fi
echo "        the portal's memory: $FULL MB ($EMPTY MB before any device)"
echo "        the database: $SIZE"
# The counts the database keeps by itself, of the devices that have each
# version and of the versions each package has, against a fresh count.
COUNTS=$("$PB" portal test-database software "$PATCHBREECH_DATABASE" 2>&1)
if [ "$(echo "$COUNTS" | cut -d' ' -f1)" = agrees ]; then
	echo "        the counts it keeps of installed software agree with a fresh count"
else
	echo "  FAIL  the counts the database keeps of installed software: $COUNTS"
	fails=$((fails + 1))
fi
# heap writes what the portal holds in memory to a file, when asked to.
heap() {
	[ -n "${SCALE_TEST_HEAP:-}" ] || return 0
	if curl -s --max-time 120 -o "$1" "http://127.0.0.1:$((PORT + 9))/debug/pprof/heap?gc=1" && [ -s "$1" ]; then
		echo "        what it holds in memory is in $1"
	else
		echo "  FAIL  what the portal holds in memory could not be written to $1"
		fails=$((fails + 1))
	fi
}
heap "${SCALE_TEST_HEAP:-}"

echo "3. every page, spreadsheet and API answer, slowest first"
fleet pages $URL "$DIR/state" --times 3 ${SCALE_TEST_PAGE_MS:+--limit "$SCALE_TEST_PAGE_MS" --except "$SOFTWARE"} >"$DIR/pages" 2>&1
if [ $? -ne 0 ]; then
	echo "  FAIL  a page took longer than ${SCALE_TEST_PAGE_MS:-any limit} ms, or could not be read"
	fails=$((fails + 1))
fi
grep -E '^(SLOW|fleet:)' "$DIR/pages" | sed 's/^/        /'
# A line of the stopwatch ends in four numbers; anything else it wrote is
# not a page's time.
timed() { grep -E ' +[0-9]+ +[0-9]+ +[0-9]+ +[0-9]+$' "$DIR/pages"; }
timed | awk '{ print $(NF-3), $0 }' | sort -n -r | head -12 | cut -d' ' -f2- | sed 's/^/        /'
SLOWEST=$(timed | awk '{ print $(NF-3) }' | sort -n -r | head -1)
if [ "$(code $URL/login)" = 200 ]; then
	AFTER=$(rss)
	echo "        the portal's memory after every page was read: $AFTER MB"
	heap "${SCALE_TEST_HEAP:-}.pages"

	echo "4. a device's calls while pages are being read"
	fleet agent $URL "$DIR/state" --times 20 >"$DIR/agent" 2>&1 || { echo "  FAIL  a device's calls could not be timed"; fails=$((fails + 1)); }
	sed 's/^/        /' "$DIR/agent"
else
	# A program that has taken more memory than the machine has is ended by
	# the machine, with no word of its own: its last words are of something
	# earlier, and the kernel's log has the rest.
	echo "  FAIL  the portal ended while its pages were being read: this fleet is more than this machine holds"
	echo "        the last page read in full: $(timed | tail -1 | awk '{ NF -= 4; print }')"
	echo "        the portal's last words: $(tail -1 "$DIR/portal.out" | cut -c1-300)"
	fails=$((fails + 1))
	echo "4. a device's calls while pages are being read"
	echo "        not timed: there is no portal to call"
fi

echo "5. starting again with all of it"
kill "$PID" 2>/dev/null; wait "$PID" 2>/dev/null
if start; then
	echo "        the portal answered after $STARTED seconds, holding $(rss) MB"
	if [ -n "${SCALE_TEST_START_S:-}" ] && [ "$STARTED" -gt "$SCALE_TEST_START_S" ]; then
		echo "  FAIL  that is longer than $SCALE_TEST_START_S seconds"
		fails=$((fails + 1))
	fi
else
	echo "  FAIL  the portal did not start again: $(tail -1 "$DIR/portal.out" | cut -c1-300)"
	fails=$((fails + 1))
	STARTED=0
fi

echo "6. a million devices, if every number grew in step (arithmetic, not a measurement)"
TIMES=$((1000000 / DEVICES))
echo "        memory: $(((FULL - EMPTY) * TIMES / 1024)) GB; the database: $((MB * TIMES / 1024)) GB; starting: $((STARTED * TIMES / 60)) minutes; the slowest page: $((${SLOWEST:-0} * TIMES / 1000)) seconds; loading at this rate: $((LOAD * TIMES / 3600)) hours"

echo
if [ "$fails" -eq 0 ]; then echo "measured"; else echo "$fails failed"; fi
exit "$fails"
