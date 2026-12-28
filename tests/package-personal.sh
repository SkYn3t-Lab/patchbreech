#!/bin/sh
# Run ON a throwaway machine with systemd whose packages are .deb or .rpm (with
# dnf, or with zypper), as a user who may use sudo and on a machine with no
# patchbreech on it. Proves the
# Linux package of patchbreech Personal, which tools/packages.sh builds:
# installed, it runs at once for the person who installed it, from where the
# package put it; the managed machine's package does not go beside it, nor it
# beside an agent; a newer package replaces it and what was chosen stays;
# removed, nothing of it runs and what was chosen is kept for the day it is
# installed again; and at the end nothing of it is left.
#
#   sh tests/package-personal.sh deb|rpm|zypper <package> <newer package> <managed package>
set -u
KIND=${1:?deb, rpm or zypper}
PKG=${2:?the package}
NEWER=${3:?a newer package}
MANAGED=${4:?the package of a managed machine}
fails=0
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
N=patchbreech-personal
case $KIND in
deb)
	add() { sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-remove "$1" 2>&1; }
	del() { sudo env DEBIAN_FRONTEND=noninteractive apt-get remove -y $N 2>&1; }
	gone() { sudo env DEBIAN_FRONTEND=noninteractive apt-get purge -y $N 2>&1; }
	have() { dpkg-query -W -f '${db:Status-Status} ${Version}\n' "$1" 2>/dev/null | sed -n 's/^installed //p'; }
	of() { dpkg-deb -f "$1" Version; }
	;;
rpm)
	add() { sudo dnf install -y "$1" 2>&1; }
	del() { sudo dnf remove -y $N 2>&1; }
	gone() { sudo dnf remove -y $N 2>&1; sudo rm -rf /var/lib/patchbreech-home; }
	have() { rpm -q --qf '%{VERSION}' "$1" 2>/dev/null | grep -v 'not installed'; }
	of() { rpm -qp --qf '%{VERSION}' "$1" 2>/dev/null; }
	;;
zypper)
	add() { sudo zypper --non-interactive install --allow-unsigned-rpm "$1" 2>&1; }
	del() { sudo zypper --non-interactive remove $N 2>&1; }
	gone() { sudo zypper --non-interactive remove $N 2>&1; sudo rm -rf /var/lib/patchbreech-home; }
	have() { rpm -q --qf '%{VERSION}' "$1" 2>/dev/null | grep -v 'not installed'; }
	of() { rpm -qp --qf '%{VERSION}' "$1" 2>/dev/null; }
	;;
*) echo "say deb, rpm or zypper"; exit 1 ;;
esac
[ -d /run/systemd/system ] || { echo "CANNOT RUN: this machine's services are not kept by systemd"; exit 3; }
[ "$(id -u)" != 0 ] || { echo "CANNOT RUN: run this as a person who may use sudo, not as root"; exit 3; }
for unit in agent home; do
	[ ! -e /etc/systemd/system/patchbreech-$unit.service ] || { echo "CANNOT RUN: this machine has patchbreech on it (patchbreech-$unit)"; exit 3; }
done
[ -z "$(have $N)$(have patchbreech)" ] || { echo "CANNOT RUN: a package of patchbreech is already installed on this machine"; exit 3; }
trap '[ -z "$(have $N)" ] || gone >/dev/null; sudo rm -rf /var/lib/patchbreech-home; sudo rm -f /etc/systemd/system/patchbreech-agent.service; sudo systemctl daemon-reload' EXIT
active() { systemctl is-active patchbreech-home 2>/dev/null | grep -c '^active$'; }
enabled() { systemctl is-enabled patchbreech-home 2>/dev/null | grep -c '^enabled$'; }
pid() { systemctl show -p MainPID --value patchbreech-home; }
P=/usr/bin/patchbreech
elsewhere() { sha256sum /usr/local/bin/patchbreech 2>/dev/null; }
had=$(elsewhere)
chosen() { $P home schedule | grep -q '4:35' && echo yes; }
# The service answers its owner: tried for half a minute after a start.
answers() {
	for _ in $(seq 1 30); do
		$P home status >/dev/null 2>&1 && { echo yes; return; }
		sleep 1
	done
	$P home status 2>&1 | head -2
}

echo "1. beside an agent it is not installed as a service"
printf '[Unit]\nDescription=stands for an agent\n[Service]\nExecStart=/bin/true\n' | sudo tee /etc/systemd/system/patchbreech-agent.service >/dev/null
out=$(add "$PKG")
check "it says that the computer is managed" "$(echo "$out" | grep -c 'This computer is managed')" 1
check "and no service is made" "$(active) $(ls /etc/systemd/system/patchbreech-home.service 2>/dev/null | wc -l)" "0 0"
gone >/dev/null
sudo rm -f /etc/systemd/system/patchbreech-agent.service
sudo systemctl daemon-reload

echo "2. installed"
add "$PKG" >/tmp/personal-add.out
check "the package is installed" "$(have $N)" "$(of "$PKG")"
check "it runs, and starts with the machine" "$(active) $(enabled)" "1 1"
check "from where the package put it" "$(sudo readlink /proc/$(pid)/exe)" /usr/bin/patchbreech
check "and no second copy is made" "$(elsewhere)" "$had"
check "it answers the person who installed it" "$(answers)" yes
check "and is that person's" "$(sudo cat /var/lib/patchbreech-home/account)" "$(id -u)"

echo "3. a managed machine's package does not go beside it"
add "$MANAGED" >/tmp/personal-managed.out
check "it is not installed" "$(have patchbreech)" ""
check "and this one still is, and runs" "$(have $N) $(active)" "$(of "$PKG") 1"

echo "4. a newer package"
$P home schedule --from 04:35 >/tmp/personal-schedule.out 2>&1
check "a time of one's own is chosen" "$(chosen)" yes
before=$(pid)
add "$NEWER" >/tmp/personal-newer.out
check "takes its place" "$(have $N)" "$(of "$NEWER")"
check "it runs again, as a new process" "$(answers) $([ "$(pid)" != "$before" ] && echo new)" "yes new"
check "and what was chosen stays" "$(chosen)" yes

echo "5. removed, and installed again"
del >/tmp/personal-del.out
check "nothing of it runs" "$(have $N)$(active) $(ls /etc/systemd/system/patchbreech-home.service /usr/bin/patchbreech 2>/dev/null | wc -l)" "0 0"
add "$NEWER" >/tmp/personal-again.out
check "installed again it runs" "$(active) $(answers)" "1 yes"
check "with what was chosen" "$(chosen)" yes

echo "6. gone"
gone >/tmp/personal-gone.out
check "nothing of it is left" "$(have $N)$(active) $(sudo ls -d /var/lib/patchbreech-home /etc/systemd/system/patchbreech-home.service /usr/bin/patchbreech 2>/dev/null | wc -l)" "0 0"
rm -f /tmp/personal-*.out
echo
[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
exit "$fails"
