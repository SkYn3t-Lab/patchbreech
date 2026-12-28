#!/bin/sh
# Run ON a throwaway machine whose services are kept by systemd, by OpenRC
# (Alpine) or by FreeBSD's rc.d, as a user who may use sudo. Proves
# "patchbreech install gateway" there: the service is
# made, started, set to start with the machine, listens, is started again
# after it is killed, takes a new command when installed over itself, and
# is gone after "uninstall". A program already at /usr/local/bin/patchbreech is
# put back as it was at the end.
#   sh tests/install-service.sh /path/to/patchbreech systemd|openrc|rcd
set -u
NEW=${1:?the program to try}
HOW=${2:?systemd, openrc or rcd}
DIR=$(mktemp -d)
fails=0
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
listening() { if command -v ss >/dev/null 2>&1; then ss -ltn | grep -c ":$1 "; else netstat -an 2>/dev/null | grep "[.:]$1 " | grep -c -i listen; fi; }
running() { pgrep -f "patchbreech gateway" | head -1; }
case $HOW in
openrc)
	FILE=/etc/init.d/patchbreech-gateway
	SAYS="(OpenRC, $FILE)"
	started() { sudo rc-service patchbreech-gateway status 2>&1 | grep -c "status: started"; }
	enabled() { sudo rc-update show default 2>/dev/null | grep -c "patchbreech-gateway"; }
	;;
rcd)
	FILE=/usr/local/etc/rc.d/patchbreech_gateway
	SAYS="(rc.d, $FILE)"
	started() { sudo service patchbreech_gateway status 2>&1 | grep -c "is running"; }
	enabled() { sudo sysrc -n patchbreech_gateway_enable 2>/dev/null | grep -c -i "^YES$"; }
	;;
systemd)
	FILE=/etc/systemd/system/patchbreech-gateway.service
	SAYS="(systemd, $FILE)"
	started() { systemctl is-active patchbreech-gateway 2>&1 | grep -c "^active$"; }
	enabled() { systemctl is-enabled patchbreech-gateway 2>/dev/null | grep -c "^enabled$"; }
	;;
*) echo "say openrc, rcd or systemd"; exit 1 ;;
esac
had=no
[ -f /usr/local/bin/patchbreech ] && had=yes && sudo cp -p /usr/local/bin/patchbreech "$DIR/as-it-was"
echo "1. install"
out=$(sudo "$NEW" install gateway --listen 127.0.0.1:18999 --cache "$DIR/cache dir" 2>&1)
check "the command says it is installed" "$(echo "$out" | grep -c -F "is installed as a service of this machine $SAYS")" 1
[ "$(echo "$out" | grep -c 'is installed')" = 1 ] || echo "$out" | head -5 | sed 's/^/        /'
sleep 3
check "the service is running" "$(started)" 1
check "and starts with the machine" "$(enabled)" 1
check "it listens where it was told" "$(listening 18999)" 1
check "it was given its arguments whole, the one with a space in it too" "$(ps axww -o args 2>/dev/null | grep -c "[p]atchbreech gateway --listen 127.0.0.1:18999 --cache $DIR/cache dir")" 1
echo "2. killed, it is started again"
pid=$(running)
sudo kill -9 "$pid"
sleep 16
again=$(running)
check "the service is running again" "$(started)" 1
check "as another process" "$([ -n "$again" ] && [ "$again" != "$pid" ] && echo yes)" yes
check "and listens again" "$(listening 18999)" 1
echo "3. installed again with another command, it runs that"
sudo "$NEW" install gateway --listen 127.0.0.1:18998 --cache "$DIR/cache dir" >/dev/null 2>&1
sleep 3
check "the service is running" "$(started)" 1
check "it listens at the new place, and not at the old" "$(listening 18998) $(listening 18999)" "1 0"
echo "4. without being root it says what it needs"
check "a plain user is told" "$("$NEW" install gateway --listen 127.0.0.1:18997 2>&1 | grep -c 'This needs an administrator')" 1
echo "5. uninstall"
out=$(sudo "$NEW" uninstall gateway 2>&1)
check "the command says it is gone" "$(echo "$out" | grep -c 'is no longer a service of this machine')" 1
sleep 2
check "the service does not start with the machine" "$(enabled)" 0
check "its definition is gone" "$(ls "$FILE" 2>/dev/null | wc -l | tr -d ' ')" 0
check "nothing runs or listens" "$(running | wc -l | tr -d ' ') $(listening 18998)" "0 0"
# The program that was there, as it was.
if [ "$had" = yes ]; then sudo cp -p "$DIR/as-it-was" /usr/local/bin/patchbreech; else sudo rm -f /usr/local/bin/patchbreech; fi
[ "$had" = no ] || check "the program that was there is back" "$(/usr/local/bin/patchbreech version)" "$("$DIR/as-it-was" version)"
sudo rm -rf "$DIR"
[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
exit "$fails"
