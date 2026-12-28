#!/bin/sh
# Run ON a throwaway machine whose services are kept by systemd, by OpenRC
# (Alpine) or by FreeBSD's rc.d, as a user who may use sudo. Proves that a
# portal hands out its own program and that one line installs an agent
# from it: the script is fetched, works out which program the machine
# needs, fetches and checks it, enrolls the machine and makes the service.
#
#   sh tests/handout.sh /path/to/patchbreech systemd|openrc|rcd
#   sh tests/handout.sh /path/to/patchbreech systemd|openrc|rcd http://127.0.0.1:18480 /path/to/token
#
# The first form starts a portal on this machine with a database of its own
# (tests/database.sh says what that needs) and makes the token itself. The
# second is for a machine with no database to give: the portal runs
# somewhere else, started with --programs and reached at a loopback
# address (through a forwarded port, say), and the token is in a file. The
# program given must be the one that portal hands out for this machine.
#
# A program and an agent service that are already on the machine are put
# back as they were at the end.
set -u
PB=${1:?the program}
HOW=${2:?systemd, openrc or rcd}
URL=${3:-}
TOKEN=${4:-}
DIR=$(mktemp -d)
chmod 755 "$DIR"
fails=0
PID=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
sum() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1; else sha256 -q "$1"; fi; }
# put copies a program into place whole, which also works while a service runs the one that is there.
put() { sudo cp -p "$1" "$2.new" && sudo mv -f "$2.new" "$2"; }
pull() { if command -v curl >/dev/null 2>&1; then curl -fsS "$1"; elif command -v wget >/dev/null 2>&1; then wget -qO- "$1"; else fetch -qo - "$1"; fi; }
case $HOW in
openrc)
	FILE=/etc/init.d/patchbreech-agent
	started() { sudo rc-service patchbreech-agent status 2>&1 | grep -c "status: started"; }
	again() { sudo rc-service patchbreech-agent restart >/dev/null 2>&1; }
	;;
rcd)
	FILE=/usr/local/etc/rc.d/patchbreech_agent
	started() { sudo service patchbreech_agent status 2>&1 | grep -c "is running"; }
	again() { sudo service patchbreech_agent restart >/dev/null 2>&1; }
	;;
systemd)
	FILE=/etc/systemd/system/patchbreech-agent.service
	started() { systemctl is-active patchbreech-agent 2>&1 | grep -c "^active$"; }
	again() { sudo systemctl daemon-reload && sudo systemctl restart patchbreech-agent; }
	;;
*) echo "say openrc, rcd or systemd"; exit 1 ;;
esac
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case $arch in x86_64 | amd64) arch=amd64 ;; aarch64 | arm64) arch=arm64 ;; esac
NAME=patchbreech-$os-$arch

if [ -z "$URL" ]; then
	. "$(dirname "$0")/database.sh"
	pb_database
	URL=http://127.0.0.1:${HANDOUT_TEST_PORT:-18486}
	mkdir "$DIR/programs"
	cp "$PB" "$DIR/programs/$NAME"
	echo "not a program" >"$DIR/programs/notes.txt"
	"$PB" portal --listen "${URL#http://}" --data "$DIR/data" --programs "$DIR/programs" >"$DIR/portal.log" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
		[ "$(code "$URL/login")" = 200 ] && break
		sleep 0.5
	done
	JAR=$DIR/cookies
	code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" "$URL/login" >/dev/null
	CSRF=$(curl -s -b "$JAR" "$URL/add" | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
	page=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d many=1 -d "label=handed out" -d uses=5 -d days=1 "$URL/add")
	TOKEN=$DIR/token
	echo "$page" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$TOKEN"
	chmod 600 "$TOKEN"
	check "the Add a device page gives the one line" "$(echo "$page" | grep -c "curl -fsS $URL/install.sh | sudo sh -s -- --enroll-file /path/to/token")" 1
fi
finish() {
	if [ -n "$PID" ]; then
		kill "$PID" 2>/dev/null
		wait "$PID" 2>/dev/null
		pb_databases_drop
	fi
	sudo rm -rf "$DIR"
}
trap finish EXIT

had=no
[ -f /usr/local/bin/patchbreech ] && had=yes && sudo cp -p /usr/local/bin/patchbreech "$DIR/program-as-it-was"
hadService=no
[ -f "$FILE" ] && hadService=yes && sudo cp -p "$FILE" "$DIR/service-as-it-was"

echo "1. the portal hands out its program to somebody who is not signed in"
pull "$URL/download/sha256sums" >"$DIR/sums" 2>/dev/null
check "the sums name the program for this machine, with the sum of the program given" "$(grep "  $NAME\$" "$DIR/sums" | cut -d' ' -f1)" "$(sum "$PB")"
pull "$URL/download/$NAME" >"$DIR/fetched" 2>/dev/null
check "the program fetched is that program" "$(sum "$DIR/fetched")" "$(sum "$PB")"
check "what is not a program is not handed out" "$(pull "$URL/download/notes.txt" 2>/dev/null | grep -c 'not a program')" 0
pull "$URL/install.sh" >"$DIR/install.sh" 2>/dev/null
check "the script names this portal" "$(grep -c "^PORTAL=$URL\$" "$DIR/install.sh")" 1

echo "2. without being root the script says what it needs, and installs nothing"
if [ "$(id -u)" != 0 ]; then
	check "a plain user is told" "$(sh "$DIR/install.sh" --enroll-file "$TOKEN" 2>&1 | grep -c 'run this as root')" 1
fi

if [ -n "$PID" ]; then
	echo "3. a download that is not what the portal says it hands out is not installed"
	echo "damaged" >>"$DIR/programs/$NAME"
	out=$(pull "$URL/install.sh" | sudo sh -s -- --enroll-file "$TOKEN" --state "$DIR/state/agent.json" 2>&1)
	check "the script refuses it" "$(echo "$out" | grep -c 'is not what the portal says it hands out; nothing was installed')" 1
	check "and nobody was enrolled" "$(sudo ls "$DIR/state/agent.json" 2>/dev/null | wc -l | tr -d ' ')" 0
	[ "$had" = no ] || check "the program that was there is untouched" "$(sum /usr/local/bin/patchbreech)" "$(sum "$DIR/program-as-it-was")"
	cp "$PB" "$DIR/programs/$NAME"
fi

echo "4. one line installs the agent"
out=$(pull "$URL/install.sh" | sudo sh -s -- --enroll-file "$TOKEN" --state "$DIR/state/agent.json" --interval 3600 2>&1)
check "the script ends with the agent installed" "$(echo "$out" | grep -c 'patchbreech agent is installed as a service of this machine')" 1
[ "$(echo "$out" | grep -c 'is installed')" = 1 ] || echo "$out" | tail -8 | sed 's/^/        /'
sleep 3
check "the first report did not wait for changelogs" "$(echo "$out" | grep 'fix from their changelogs' | grep -vc ' read=0 ')" 0
check "the program where programs live is the one the portal handed out" "$(sum /usr/local/bin/patchbreech)" "$(sum "$PB")"
check "the machine is enrolled" "$(sudo ls "$DIR/state/agent.json" 2>/dev/null | wc -l | tr -d ' ')" 1
check "the service is running" "$(started)" 1
check "it reports to the portal the script came from" "$(ps axww -o args 2>/dev/null | grep -c "[p]atchbreech agent --portal $URL ")" 1
if [ -n "$PID" ]; then
	check "the portal lists the machine" "$(curl -s -b "$JAR" "$URL/" | grep -c '<td class="name"><a href="/devices/')" 1
	check "the token has enrolled one machine of its five" "$(curl -s -b "$JAR" "$URL/add" | grep -c '1 of 5 enrolled, 4 left')" 1
fi

echo "5. the machine is left as it was"
if [ "$hadService" = yes ]; then
	sudo cp -p "$DIR/service-as-it-was" "$FILE"
	put "$DIR/program-as-it-was" /usr/local/bin/patchbreech
	again
	sleep 3
	check "the agent that was there runs again, as it was" "$(started) $(sum /usr/local/bin/patchbreech)" "1 $(sum "$DIR/program-as-it-was")"
	check "and no longer reports to the test's portal" "$(ps axww -o args 2>/dev/null | grep -c "[p]atchbreech agent --portal $URL ")" 0
else
	sudo /usr/local/bin/patchbreech uninstall agent >/dev/null 2>&1
	sleep 2
	check "the service is gone" "$(ls "$FILE" 2>/dev/null | wc -l | tr -d ' ') $(ps axww -o args 2>/dev/null | grep -c '[p]atchbreech agent ')" "0 0"
	if [ "$had" = yes ]; then put "$DIR/program-as-it-was" /usr/local/bin/patchbreech; else sudo rm -f /usr/local/bin/patchbreech; fi
fi
[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
exit "$fails"
