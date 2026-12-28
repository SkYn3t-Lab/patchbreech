#!/bin/sh
# Run ON a throwaway machine with systemd whose packages are .deb or .rpm,
# as a user who may use sudo. Proves the Linux package of the agent, which
# tools/packages.sh builds: installed bare it starts nothing and says what
# it needs; with a portal named it enrolls the machine and runs; a newer
# package replaces it and the agent goes on under the new one; removed, it
# stops and leaves the settings; installed where the settings already are,
# it starts by itself; and at the end nothing of it is left.
#
#   sh tests/package.sh /path/to/patchbreech deb|rpm <package> <newer package>
#   sh tests/package.sh /path/to/patchbreech deb|rpm <package> <newer package> http://127.0.0.1:18480 /path/to/token
#
# The first form starts a portal on this machine with a database of its own
# (tests/database.sh says what that needs) and makes the token itself. The
# second is for a machine with no database to give: the portal runs
# somewhere else and is reached at a loopback address (through a forwarded
# port, say), and the token, good for two machines or more, is in a file.
#
# An agent that "patchbreech install agent" made on the machine, with its
# settings and its identity, is set aside first and put back at the end.
set -u
PB=${1:?the program}
KIND=${2:?deb or rpm}
PKG=${3:?the package}
NEWER=${4:?a newer package}
URL=${5:-}
TOKEN=${6:-}
DIR=$(mktemp -d)
chmod 755 "$DIR"
fails=0
PID=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
case $KIND in
deb)
	add() { sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y "$1" 2>&1; }
	del() { sudo env DEBIAN_FRONTEND=noninteractive apt-get remove -y patchbreech 2>&1; }
	gone() { sudo env DEBIAN_FRONTEND=noninteractive apt-get purge -y patchbreech 2>&1; }
	# dpkg remembers a package that was removed and not purged; only one
	# that is installed counts.
	have() { dpkg-query -W -f '${db:Status-Status} ${Version}\n' patchbreech 2>/dev/null | sed -n 's/^installed //p'; }
	of() { dpkg-deb -f "$1" Version; }
	;;
rpm)
	add() { sudo dnf install -y "$1" 2>&1; }
	del() { sudo dnf remove -y patchbreech 2>&1; }
	gone() { sudo dnf remove -y patchbreech 2>&1; }
	have() { rpm -q --qf '%{VERSION}' patchbreech 2>/dev/null | grep -v 'not installed'; }
	of() { rpm -qp --qf '%{VERSION}' "$1" 2>/dev/null; }
	;;
*) echo "say deb or rpm"; exit 1 ;;
esac
[ -d /run/systemd/system ] || { echo "CANNOT RUN: this machine's services are not kept by systemd"; exit 3; }
[ -z "$(have)" ] || { echo "CANNOT RUN: the package is already installed on this machine"; exit 3; }
active() { systemctl is-active patchbreech-agent 2>/dev/null | grep -c '^active$'; }
enabled() { systemctl is-enabled patchbreech-agent 2>/dev/null | grep -c '^enabled$'; }
pid() { systemctl show -p MainPID --value patchbreech-agent; }

if [ -z "$URL" ]; then
	. "$(dirname "$0")/database.sh"
	pb_database
	URL=http://127.0.0.1:${PACKAGE_TEST_PORT:-18487}
	"$PB" portal --listen "${URL#http://}" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
		[ "$(code "$URL/login")" = 200 ] && break
		sleep 0.5
	done
	JAR=$DIR/cookies
	code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" "$URL/login" >/dev/null
	CSRF=$(curl -s -b "$JAR" "$URL/add" | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
	TOKEN=$DIR/token
	curl -s -b "$JAR" -d "csrf=$CSRF" -d many=1 -d "label=packaged" -d uses=5 -d days=1 "$URL/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$TOKEN"
fi
listed() { curl -s -b "$JAR" "$URL/" | grep -c '<td class="name"><a href="/devices/'; }

# What "patchbreech install agent" made here is set aside.
UNIT=/etc/systemd/system/patchbreech-agent.service
aside=no
if [ -e "$UNIT" ]; then
	aside=yes
	sudo systemctl disable --now patchbreech-agent >/dev/null 2>&1
	sudo mkdir "$DIR/aside"
	sudo mv "$UNIT" "$DIR/aside/unit"
	[ ! -e /var/lib/patchbreech ] || sudo mv /var/lib/patchbreech "$DIR/aside/identity"
	[ ! -e /etc/patchbreech ] || sudo mv /etc/patchbreech "$DIR/aside/settings"
	sudo systemctl daemon-reload
fi
finish() {
	[ -z "$(have)" ] || gone >/dev/null
	sudo rm -rf /etc/patchbreech /var/lib/patchbreech
	if [ "$aside" = yes ]; then
		[ ! -e "$DIR/aside/identity" ] || sudo mv "$DIR/aside/identity" /var/lib/patchbreech
		[ ! -e "$DIR/aside/settings" ] || sudo mv "$DIR/aside/settings" /etc/patchbreech
		sudo mv "$DIR/aside/unit" "$UNIT"
		sudo systemctl daemon-reload
		sudo systemctl enable --now patchbreech-agent >/dev/null 2>&1
		sleep 2
		check "the agent that was on the machine runs again, and starts with it" "$(active) $(enabled)" "1 1"
	fi
	if [ -n "$PID" ]; then
		kill "$PID" 2>/dev/null
		wait "$PID" 2>/dev/null
		pb_databases_drop
	fi
	sudo rm -rf "$DIR"
	[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
	exit "$fails"
}
trap finish EXIT

echo "1. installed bare, it starts nothing and says what it needs"
out=$(add "$PKG")
check "the package is installed, at its version" "$(have)" "$(of "$PKG")"
check "it says to name the portal" "$(echo "$out" | grep -c 'name the portal in /etc/patchbreech/agent.env')" 1
check "the program is the one the package was built from" "$(/usr/bin/patchbreech version)" "$("$PB" version)"
check "the settings are there for the administrator alone" "$(sudo stat -c %a /etc/patchbreech /etc/patchbreech/agent.env | tr '\n' ' ')" "700 600 "
check "nothing runs, and nothing starts with the machine" "$(active) $(enabled)" "0 0"

echo "2. with a portal named, it enrolls the machine and runs"
sudo cp "$TOKEN" /etc/patchbreech/token
sudo chmod 600 /etc/patchbreech/token
sudo sed -i "s|^PATCHBREECH_PORTAL=.*|PATCHBREECH_PORTAL=$URL|" /etc/patchbreech/agent.env
sudo systemctl enable --now patchbreech-agent >/dev/null 2>&1
sleep 5
check "the service runs, and starts with the machine" "$(active) $(enabled)" "1 1"
check "the machine has its identity" "$(sudo ls /var/lib/patchbreech/agent.json 2>/dev/null | wc -l)" 1
[ -z "$PID" ] || check "the portal lists it" "$(listed)" 1
[ "$(active)" = 1 ] || sudo journalctl -u patchbreech-agent -n 5 --no-pager | sed 's/^/        /'

echo "3. a newer package replaces it, and the agent goes on under it"
before=$(pid)
add "$NEWER" >/dev/null
sleep 5
check "the package is at the newer version" "$(have)" "$(of "$NEWER")"
check "the service runs, as another process" "$(active) $([ "$(pid)" != "$before" ] && [ "$(pid)" != 0 ] && echo another)" "1 another"
check "the settings were left as they were" "$(sudo grep -c "^PATCHBREECH_PORTAL=$URL\$" /etc/patchbreech/agent.env)" 1
[ -z "$PID" ] || check "the portal still lists one machine" "$(listed)" 1

echo "4. removed, it stops and leaves the settings"
del >/dev/null
sleep 2
check "the package is gone" "$(have | grep -c .)" 0
check "nothing runs, and nothing starts with the machine" "$(active) $(enabled) $(pgrep -f '/usr/bin/patchbreech agent' | wc -l)" "0 0 0"
check "the program is gone" "$(ls /usr/bin/patchbreech 2>/dev/null | wc -l)" 0
check "the settings and the identity stay" "$(sudo ls /etc/patchbreech/agent.env /var/lib/patchbreech/agent.json 2>/dev/null | wc -l)" 2

echo "5. installed where the settings already are, it starts by itself"
out=$(add "$PKG")
sleep 5
check "the service runs, and starts with the machine" "$(active) $(enabled)" "1 1"
check "it does not ask for the portal to be named" "$(echo "$out" | grep -c 'name the portal')" 0
[ -z "$PID" ] || check "the machine is the one it was: the portal lists one, and the token enrolled one" "$(listed) $(curl -s -b "$JAR" "$URL/add" | grep -c '1 of 5 enrolled, 4 left')" "1 1"

echo "6. taken off the machine, nothing of it is left"
gone >/dev/null
sleep 2
check "the package is gone, and nothing runs" "$(have | grep -c .) $(active) $(pgrep -f '/usr/bin/patchbreech agent' | wc -l)" "0 0 0"
check "no file of the package is left" "$(ls /usr/bin/patchbreech /usr/lib/systemd/system/patchbreech-agent.service /usr/share/patchbreech 2>/dev/null | wc -l)" 0
[ "$KIND" != deb ] || check "purged, the settings and the identity are gone too" "$(sudo ls -d /etc/patchbreech /var/lib/patchbreech 2>/dev/null | wc -l)" 0
