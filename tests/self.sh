#!/bin/sh
# Run ON a throwaway Linux machine, as a user who may use sudo. End-to-end
# test of an agent that is updated from its own portal.
#
#   sh tests/self.sh /path/to/patchbreech
#
# A newer program is made of the one under test by writing another version
# of the same length over its own in a copy, and is signed with a key made
# up here, which the agent is told of. A portal hands that out, and a
# job has a real agent, run as root and started again whenever it ends, take
# it. Then the portal hands out one that is newer still and cannot report,
# because the address it reports to is spelled wrong in it: that one is
# ended until the old one must come back. Everything is in a folder of the
# test's own; no service is touched. Takes about two minutes.
set -u
PB=${1:?usage: self.sh /path/to/patchbreech}
PORT=${SELF_TEST_PORT:-18517}
URL=http://127.0.0.1:$PORT
fails=0
PID=
SERVICE=
DIR=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }

[ -x "$PB" ] || { echo "CANNOT RUN: $PB is not a program that can be run"; exit 3; }
SIGN=${SIGN_TOOL:-$PB-sign}
[ -x "$SIGN" ] || { echo "CANNOT RUN: $SIGN, the built tools/sign, is not there"; exit 3; }
for tool in curl sudo sha256sum; do
	command -v "$tool" >/dev/null || { echo "CANNOT RUN: $tool is not installed"; exit 3; }
done
[ "$(code "$URL/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $PORT"; exit 3; }
case $(uname -m) in
x86_64) NAME=patchbreech-linux-amd64 ;;
aarch64) NAME=patchbreech-linux-arm64 ;;
*) echo "CANNOT RUN: this test knows amd64 and arm64"; exit 3 ;;
esac
. "$(dirname "$0")/database.sh"
pb_database
DIR=$(mktemp -d)
chmod 755 "$DIR"
mkdir "$DIR/programs" "$DIR/bin"
JAR=$DIR/cookies

finish() {
	touch "$DIR/stop"
	[ ! -s "$DIR/agent.pid" ] || sudo kill "$(cat "$DIR/agent.pid")" 2>/dev/null
	[ -z "$PID" ] || kill "$PID" 2>/dev/null
	# The one that starts the agent again sees the file above only while
	# the folder is there: it has to be gone first.
	[ -z "$PID$SERVICE" ] || wait $PID $SERVICE 2>/dev/null
	pb_databases_drop
	[ "$fails" = 0 ] || sed 's/^/        the agent says: /' "$DIR/agent.log" | cut -c1-300 | tail -60
	sudo rm -rf "$DIR"
	[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
	exit "$fails"
}
trap finish EXIT

page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
state() { page "$1" | sed -n 's/.*<summary><strong>[^<]*<\/strong> <span class="label [a-z ]*">\([a-z]*\)<\/span>.*/\1/p' | head -1; }
settle() {
	n=0
	while [ $n -lt "$2" ]; do
		case $(state "$1") in "" | queued | running | held) ;; *) return 0 ;; esac
		sleep 2
		n=$((n + 2))
	done
	echo "        the run stands at: $(state "$1")"
	tail -6 "$DIR/agent.log" | cut -c1-300 | sed 's/^/        the agent says: /'
	return 1
}
# upto <seconds> <what it should print> <command...>: waits for it.
upto() {
	n=0
	most=$1
	want=$2
	shift 2
	while [ $n -lt "$most" ] && [ "$("$@")" != "$want" ]; do
		sleep 1
		n=$((n + 1))
	done
	"$@"
}
portal() {
	"$PB" portal --listen "127.0.0.1:$PORT" --data "$DIR/data" --programs "$DIR/programs" >>"$DIR/portal.log" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
		[ "$(code "$URL/login")" = 200 ] && break
		sleep 0.5
	done
}
inplace() { "$DIR/bin/patchbreech" version | cut -d' ' -f2; }
reported() { page "/devices/$DEV" | grep -o "patchbreech [0-9][0-9.]*[0-9]" | head -1 | cut -d' ' -f2; }
stranger() { page "/devices/$DEV" | grep -c '<span class="meta">[^<]*which this program does not know'; }
offered() { page "/devices/$DEV" | grep -c 'name="item" value="patchbreech|patchbreech"'; }
scan() {
	JOB=$(post "/devices/$DEV/act" -d do=check)
	settle "$JOB" 200
}

OLD=$("$PB" version | cut -d' ' -f2)
NEW=99${OLD#??}
NEWEST=99.9${OLD#????}
was=$(echo "$OLD" | sed 's/\./\\./g')
sed "s/$was/$NEW/g" "$PB" >"$DIR/new"
sed -e "s/$was/$NEWEST/g" -e 's|/api/v1/report|/api/v1/rep0rt|g' "$PB" >"$DIR/newest"
chmod 755 "$DIR/new" "$DIR/newest"
echo "1. programs of versions $OLD, $NEW and $NEWEST"
check "the two that were made say so" "$("$DIR/new" version) $("$DIR/newest" version)" "patchbreech $NEW patchbreech $NEWEST"
cp "$PB" "$DIR/bin/patchbreech"
head -c 64 /dev/urandom | od -An -v -tx1 | tr -d ' \n' >"$DIR/secret"
head -c 64 /dev/urandom | od -An -v -tx1 | tr -d ' \n' >"$DIR/other"
"$SIGN" key <"$DIR/secret" >"$DIR/keys"
# hand <program> <version> <secret>: what the portal has from now on.
hand() {
	cp "$1" "$DIR/programs/$NAME"
	(cd "$DIR/programs" && sha256sum "$NAME") >"$DIR/sums"
	"$SIGN" list "$2" "$DIR/sums" "$DIR/programs/programs.signed" <"$3"
}
hand "$DIR/new" "$NEW" "$DIR/other"
portal
check "the portal is up" "$(code "$URL/login")" 200
check "and says which version it hands out" "$(curl -s -D - -o /dev/null "$URL/download/sha256sums" | tr -d '\r' | sed -n 's/^X-Patchbreech-Version: //p')" "$NEW"
code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" "$URL/login" >/dev/null
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$JAR" -d "csrf=$CSRF" "$URL/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"
# What a service does: the agent is started again whenever it ends.
cat >"$DIR/service" <<'EOF'
while [ -d "$1" ] && [ ! -e "$1/stop" ]; do
	sh -c 'echo $$ >"$1/agent.pid"; exec "$1/bin/patchbreech" agent --portal "$2" --enroll-file "$1/enroll" --state "$1/agent.json" --update-keys "$1/keys" --poll 2 --no-inside --host "$1/no-docker"' sh "$1" "$2"
	sleep 1
done
EOF
sudo sh "$DIR/service" "$DIR" "$URL" >"$DIR/agent.log" 2>&1 &
SERVICE=$!
DEV=
n=0
while [ -z "$DEV" ] && [ $n -lt 120 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
	sleep 1
	n=$((n + 1))
done
check "the agent enrolled" "$([ -n "$DEV" ] && echo yes)" yes
check "a version signed with a key it does not know is shown with the reason, and cannot be picked" "$(upto 180 1 stranger) $(offered)" "1 0"
JOB=$(post /jobs -d "title=A program of somebody else" -d "device=$DEV" -d mode=match -d match=patchbreech -d when=now -d reboot=never)
settle "$JOB" 200
check "and a job does not install it" "$(inplace)" "$OLD"
kill "$PID"
wait "$PID" 2>/dev/null
hand "$DIR/new" "$NEW" "$DIR/secret"
portal
sleep 5
scan
check "signed with the key it was told of, its own program is a pending update" "$(upto 60 1 offered) $(stranger)" "1 0"

echo "2. a job installs it"
pid=$(cat "$DIR/agent.pid")
JOB=$(post /jobs -d "title=The agent itself" -d "device=$DEV" -d mode=match -d match=patchbreech -d when=now -d reboot=never)
settle "$JOB" 200
check "the job is done" "$(state "$JOB")" "done"
check "the new program is in place" "$(inplace)" "$NEW"
scan
check "the agent went on as the new program, under the same number" "$(cat "$DIR/agent.pid") $(sudo readlink "/proc/$pid/exe")" "$pid $DIR/bin/patchbreech"
check "and says so to the portal" "$(reported)" "$NEW"
check "nothing of the change is left" "$(find "$DIR/bin" "$DIR"/agent.json.self 2>/dev/null | sort | tr '\n' ' ')" "$DIR/bin $DIR/bin/patchbreech "
check "it is no longer pending" "$(offered)" 0

echo "3. one that does not reach the portal"
kill "$PID"
wait "$PID" 2>/dev/null
hand "$DIR/newest" "$NEWEST" "$DIR/secret"
portal
sleep 5
scan
check "the newer one is pending" "$(offered)" 1
JOB=$(post /jobs -d "title=The agent itself again" -d "device=$DEV" -d mode=match -d match=patchbreech -d when=now -d reboot=never)
settle "$JOB" 200
check "it is in place" "$(upto 20 "$NEWEST" inplace)" "$NEWEST"
sleep 4
for _ in 1 2 3; do
	sudo kill -9 "$(cat "$DIR/agent.pid")"
	sleep 4
done
check "after three starts without a report the one before is back" "$(upto 30 "$NEW" inplace)" "$NEW"
sleep 3
scan
check "and reports" "$(reported)" "$NEW"
check "it is not offered again" "$(offered)" 0
check "and the page says why" "$(page "/devices/$DEV" | grep -c 'did not reach the portal, so the version before was put back')" 1
