#!/bin/sh
# Start a portal filled with made-up devices, jobs and accounts, to look at
# or to photograph. Nothing real is scanned and nothing is installed: the
# devices are played by hand over the agent's own API.
#
#   sh tools/demo.sh /path/to/patchbreech [listen address, default 127.0.0.1:18490]
#
# The portal keeps its state in PostgreSQL. It uses the database that
# PATCHBREECH_DATABASE or PATCHBREECH_DATABASE_FILE names, which has to be an
# empty one. Without either, it makes one on the server that
# PATCHBREECH_TEST_DATABASE names, as the tests do (tests/database.sh).
#
# The portal is left running. Its address, its process and the file that
# holds its administrator token are printed at the end; stop it by ending
# that process and delete the folder it names. A database this script made
# is named there too, with the command that removes it.
set -u
PB=${1:?usage: demo.sh /path/to/patchbreech [listen address]}
LISTEN=${2:-127.0.0.1:18490}
URL=http://127.0.0.1:${LISTEN##*:}
DIR=$(mktemp -d)
JAR=$DIR/cookies
MADE=""
if [ -z "${PATCHBREECH_DATABASE:-}${PATCHBREECH_DATABASE_FILE:-}" ]; then
	if [ -z "${PATCHBREECH_TEST_DATABASE:-}" ]; then
		echo "demo.sh: the portal needs a database. Set PATCHBREECH_DATABASE to the address of an empty one, or PATCHBREECH_TEST_DATABASE to a server this script may make one on"
		rm -rf "$DIR"
		exit 3
	fi
	if ! PATCHBREECH_DATABASE=$("$PB" portal test-database create 2>&1); then
		echo "demo.sh: no database could be made on the server PATCHBREECH_TEST_DATABASE names: $PATCHBREECH_DATABASE"
		rm -rf "$DIR"
		exit 3
	fi
	export PATCHBREECH_DATABASE
	MADE=${PATCHBREECH_DATABASE##*/}
	MADE=${MADE%%\?*} # the name alone, without the address's settings
fi

"$PB" portal --listen "$LISTEN" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
for _ in $(seq 1 50); do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.2
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(curl -s -b "$JAR" $URL/add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
form() { # path field...
	path=$1
	shift
	curl -s -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
join() { # name -> "id.secret"
	token=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
	curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$token\",\"hostname\":\"$1\"}" $URL/api/v1/enroll |
		sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'
}
api() { # device path json
	curl -s -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$3" "$URL/api/v1/$2"
}
ask() { api "$1" poll '{"caps":{"root":true,"scripts":true,"reboot":true}}' | sed -n 's/.*"tasks":\[{"id":"\([0-9a-f]*\)".*/\1/p'; }

# What a scan found when it checked each machine's security settings: a few
# of the checks for each system, in the words the program uses for them.
chk() { # id group status title why found fix reason control
	printf '{"id":"%s","group":"%s","status":"%s","title":"%s","why":"%s","found":"%s","fix":"%s","reason":"%s","refs":["NIST SP 800-53 Rev. 5 %s"]}' "$@"
}
W_ROOT='The root account exists on every machine, so a password for it is the first thing guessed.'
W_PASS='A key cannot be guessed the way a password can, and a server that takes passwords is tried by every scanner on the network.'
W_X11='A forwarded X11 session gives the server'"'"'s side a way back to the display of whoever connected.'
W_FW='Without one, every service that listens is reachable by everything that can reach the machine.'
W_UPD='A fix that waits for someone to install it leaves the hole open for as long as it waits.'
W_AUDIT='It keeps the record of who did what that an investigation starts from.'
W_TIME='Logs from machines whose clocks disagree cannot be put in order, and certificates and tickets fail on a clock that is off.'
W_MAC='It confines a program that has been taken over to what that program was meant to do.'
W_TMP='Everyone can write there, so it is where an attacker'"'"'s first file lands; these options keep that file from being run or from carrying privileges.'
W_ASLR='An attack that needs to know where code or data sits in memory fails when that changes on every start.'
F_PASS='Set PasswordAuthentication no in /etc/ssh/sshd_config or a file under /etc/ssh/sshd_config.d, then reload the SSH server.'
T_ROOT='Root cannot sign in over SSH with a password'
T_PASS='SSH does not accept passwords'
T_X11='SSH does not forward graphical sessions'
T_FW='A firewall filters incoming traffic'
T_UPD='Security updates are installed automatically'
T_AUDIT='The audit daemon is recording'
T_TIME='The clock is kept in step with a time source'
T_MAC='SELinux or AppArmor is enforcing'
T_TMP='/tmp cannot hold device files, privileged programs or anything that runs'
T_ASLR='Programs are loaded at random addresses'
S_WEB="$(chk ssh-root-login ssh passed "$T_ROOT" "$W_ROOT" 'PermitRootLogin is prohibit-password.' '' '' AC-17),\
$(chk ssh-password-auth ssh failed "$T_PASS" "$W_PASS" 'PasswordAuthentication is yes.' "$F_PASS" '' IA-2),\
$(chk ssh-x11-forwarding ssh failed "$T_X11" "$W_X11" 'X11Forwarding is yes.' 'Set X11Forwarding no in /etc/ssh/sshd_config, then reload the SSH server.' '' CM-7),\
$(chk fw-incoming system failed "$T_FW" "$W_FW" 'No rule filters incoming traffic: nftables has no ruleset and ufw is inactive.' 'Allow what must be reached, then turn the firewall on (ufw enable), or load an nftables ruleset whose input chain drops by default.' '' SC-7),\
$(chk updates-automatic system passed "$T_UPD" "$W_UPD" 'unattended-upgrades installs security updates every day.' '' '' SI-2),\
$(chk audit-daemon system failed "$T_AUDIT" "$W_AUDIT" 'The audit tools are not installed (there is no auditctl), so no audit daemon runs.' 'Install auditd and enable its service.' '' AU-12),\
$(chk time-sync system passed "$T_TIME" "$W_TIME" 'The clock is synchronized, by systemd-timesyncd.' '' '' AU-8),\
$(chk mac-enforcing system passed "$T_MAC" "$W_MAC" 'AppArmor is enforcing 42 profiles.' '' '' AC-6),\
$(chk mnt-tmp system not_applicable "$T_TMP" "$W_TMP" '' '' '/tmp is not a file system of its own on this machine.' CM-7),\
$(chk kern-aslr kernel passed "$T_ASLR" "$W_ASLR" 'kernel.randomize_va_space is 2.' '' '' SI-16)"
S_DB="$(chk ssh-root-login ssh failed "$T_ROOT" "$W_ROOT" 'PermitRootLogin is yes.' 'Set PermitRootLogin prohibit-password in /etc/ssh/sshd_config, then reload the SSH server.' '' AC-17),\
$(chk ssh-password-auth ssh failed "$T_PASS" "$W_PASS" 'PasswordAuthentication is yes.' "$F_PASS" '' IA-2),\
$(chk ssh-x11-forwarding ssh passed "$T_X11" "$W_X11" 'X11Forwarding is no.' '' '' CM-7),\
$(chk fw-incoming system passed "$T_FW" "$W_FW" 'firewalld is running and its default zone refuses what no rule allows.' '' '' SC-7),\
$(chk updates-automatic system failed "$T_UPD" "$W_UPD" 'dnf-automatic is not installed.' 'Install dnf-automatic and enable dnf-automatic-install.timer, or patch on a schedule with a patchbreech policy.' '' SI-2),\
$(chk audit-daemon system passed "$T_AUDIT" "$W_AUDIT" 'auditd is recording.' '' '' AU-12),\
$(chk time-sync system passed "$T_TIME" "$W_TIME" 'The clock is synchronized, by chronyd.' '' '' AU-8),\
$(chk mac-enforcing system passed "$T_MAC" "$W_MAC" 'SELinux is enforcing.' '' '' AC-6),\
$(chk mnt-tmp system failed "$T_TMP" "$W_TMP" '/tmp is mounted without nodev, nosuid and noexec.' 'Add nodev, nosuid and noexec to the options of /tmp in /etc/fstab and mount it again.' '' CM-7),\
$(chk kern-aslr kernel passed "$T_ASLR" "$W_ASLR" 'kernel.randomize_va_space is 2.' '' '' SI-16)"
S_NAS="$(chk ssh-root-login ssh passed "$T_ROOT" "$W_ROOT" 'PermitRootLogin is no.' '' '' AC-17),\
$(chk ssh-password-auth ssh passed "$T_PASS" "$W_PASS" 'PasswordAuthentication is no, and keyboard-interactive sign-in is off.' '' '' IA-2),\
$(chk ssh-x11-forwarding ssh passed "$T_X11" "$W_X11" 'X11Forwarding is no.' '' '' CM-7),\
$(chk fw-incoming system failed "$T_FW" "$W_FW" 'No rule filters incoming traffic: nftables has no ruleset.' 'Load an nftables ruleset whose input chain drops by default, after allowing what must be reached.' '' SC-7),\
$(chk updates-automatic system failed "$T_UPD" "$W_UPD" 'unattended-upgrades is not installed.' 'Install unattended-upgrades and turn it on, or patch on a schedule with a patchbreech policy.' '' SI-2),\
$(chk time-sync system passed "$T_TIME" "$W_TIME" 'The clock is synchronized, by systemd-timesyncd.' '' '' AU-8),\
$(chk kern-aslr kernel passed "$T_ASLR" "$W_ASLR" 'kernel.randomize_va_space is 2.' '' '' SI-16)"
NOT_ROOT='patchbreech was not running as root here, which this needs.'
S_BSD="$(chk bsd-ssh-root-login ssh not_checked "$T_ROOT" "$W_ROOT" '' '' "Reading the SSH server's settings (sshd -T) failed: sshd: no hostkeys available -- exiting. $NOT_ROOT" AC-17),\
$(chk bsd-ssh-password-auth ssh not_checked "$T_PASS" "$W_PASS" '' '' "Reading the SSH server's settings (sshd -T) failed: sshd: no hostkeys available -- exiting. $NOT_ROOT" IA-2),\
$(chk bsd-kern-securelevel kernel failed 'The kernel runs at a security level that holds even root back' 'Below level 1, whoever becomes root can clear the flags that protect system files, load a kernel module and write to disks directly.' 'kern.securelevel is -1.' 'Set kern_securelevel_enable=YES and kern_securelevel=1 in /etc/rc.conf and restart.' '' AC-6),\
$(chk bsd-kern-see-other-uids kernel failed "Users cannot see other users' processes" 'A process list shows what everyone else runs and with which arguments, which sometimes include a password.' 'security.bsd.see_other_uids is 1.' 'Set security.bsd.see_other_uids=0 in /etc/sysctl.conf.' '' SC-4),\
$(chk bsd-pkg-audit system passed 'Installed packages are compared with the list of known vulnerabilities every night' 'A package with a published hole is otherwise found only when someone thinks to run pkg audit.' 'The nightly security run includes pkg audit.' '' '' RA-5),\
$(chk bsd-kern-aslr kernel passed "$T_ASLR" "$W_ASLR" 'kern.elf64.aslr.enable is 1.' '' '' SI-16)"
S_WIN="$(chk win-fw-public network passed 'The firewall is on for public networks' 'Without the firewall, every service that listens is reachable by everything that can reach the machine.' 'The firewall is on for the Public profile.' '' '' SC-7),\
$(chk win-av-realtime protection passed 'Microsoft Defender checks files as they are opened' 'With real-time protection off, malicious software is found only by a later scan, after it has run.' 'Real-time protection is on.' '' '' SI-3),\
$(chk win-bitlocker-system protection failed 'BitLocker protects the system drive' 'Without it, whoever takes the disk or starts the machine from another one reads everything on it.' 'The system drive C: is not encrypted.' 'Turn BitLocker on for the system drive and keep its recovery key somewhere safe.' '' SC-28),\
$(chk win-secure-boot protection passed 'Secure Boot is on' 'It keeps the firmware from starting a boot loader nobody signed, which is where the most persistent malicious software hides.' 'Secure Boot is on.' '' '' SI-7),\
$(chk win-pw-length accounts failed 'Passwords must be at least eight characters long' 'Every character less makes a password many times quicker to guess, and at 0 an account may have none.' 'The minimum password length is 0.' 'Set the minimum password length to 8 or more in the password policy.' '' IA-5),\
$(chk win-lockout-threshold accounts failed 'An account locks after at most ten failed sign-ins' 'With no lockout a password can be guessed at as fast as the machine answers.' 'Accounts never lock: the lockout threshold is 0.' 'Set the account lockout threshold to 10 or fewer in the account lockout policy.' '' AC-7),\
$(chk win-rdp-nla remote not_applicable 'Remote Desktop asks who is connecting before it opens a session' 'Without Network Level Authentication anyone who can reach the port gets a sign-in screen, and the session behind it, to attack.' '' '' 'Remote Desktop is turned off.' AC-17),\
$(chk win-smb1-server network passed 'The machine does not serve files over SMB version 1' 'SMB 1 has no protection against tampering and is the protocol the largest worms of the last decade spread through.' 'The SMB 1 server is off.' '' '' CM-7)"

WEB=$(join web-01)
DB=$(join db-01)
WIN=$(join build-win)
NAS=$(join attic-nas)
BSD=$(join bsd-gw)
ARCH=$(join dev-arch)

# What two of the devices run in containers, and what is installed inside
# each: three read, one with no shell in it, one with no package manager
# and one that was paused when the agent came to read it.
NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
INSIDE_WEB='{"containers":[{"name":"metrics","id":"3e7a91c05d2b3e7a91c05d2b3e7a91c05d2b3e7a91c05d2b3e7a91c05d2b3e7a","image":"prom/node-exporter:v1.8.2","image_id":"sha256:91b04c7e22fa91b04c7e22fa91b04c7e22fa91b04c7e22fa91b04c7e22fa91b0","system":"BusyBox","state":"no-packages","note":"A shell answered in this container, but no package manager this program knows gave a list: what it holds was not installed as packages, or its list is closed to an unprivileged user, which is what the reading runs as.","read_at":"'"$NOW"'"},{"name":"paste","id":"c4d81f6a0b93c4d81f6a0b93c4d81f6a0b93c4d81f6a0b93c4d81f6a0b93c4d8","image":"paste/app:stable","image_id":"sha256:e3547da54e43e3547da54e43e3547da54e43e3547da54e43e3547da54e43e354","state":"no-shell","note":"There is no shell in this container (an image built from scratch, or a \"distroless\" one), so nothing in it can be asked what is installed. That is not the same as nothing being installed.","read_at":"'"$NOW"'"},{"name":"proxy","id":"7f20a6b9d1e47f20a6b9d1e47f20a6b9d1e47f20a6b9d1e47f20a6b9d1e47f20","image":"nginx:alpine","image_id":"sha256:5e1bcd7a9c105e1bcd7a9c105e1bcd7a9c105e1bcd7a9c105e1bcd7a9c105e1b","system":"Alpine Linux v3.21","system_id":"alpine","version":"3.21.3","state":"read","read_at":"'"$NOW"'","packages":[{"kind":"apk","name":"alpine-baselayout","version":"3.6.8-r1"},{"kind":"apk","name":"busybox","version":"1.37.0-r12"},{"kind":"apk","name":"ca-certificates","version":"20241121-r1"},{"kind":"apk","name":"curl","version":"8.12.1-r1"},{"kind":"apk","name":"libcrypto3","version":"3.3.3-r0"},{"kind":"apk","name":"libssl3","version":"3.3.3-r0"},{"kind":"apk","name":"musl","version":"1.2.5-r9"},{"kind":"apk","name":"nginx","version":"1.27.4-r1"},{"kind":"apk","name":"pcre2","version":"10.43-r0"},{"kind":"apk","name":"tzdata","version":"2025b-r0"},{"kind":"apk","name":"zlib","version":"1.3.1-r2"}]}]}'
INSIDE_ARCH='{"containers":[{"name":"backup","id":"6b3f0e92a7c56b3f0e92a7c56b3f0e92a7c56b3f0e92a7c56b3f0e92a7c56b3f","image":"restic/restic:0.17.3","image_id":"sha256:f1a27d5c08e3f1a27d5c08e3f1a27d5c08e3f1a27d5c08e3f1a27d5c08e3f1a2","state":"not-read","note":"The container is paused, and nothing can be run in a paused container.","read_at":"'"$NOW"'"},{"name":"cache","id":"a09c3d17e6b2a09c3d17e6b2a09c3d17e6b2a09c3d17e6b2a09c3d17e6b2a09c","image":"redis:7-alpine","image_id":"sha256:2b6f08d4c1a72b6f08d4c1a72b6f08d4c1a72b6f08d4c1a72b6f08d4c1a72b6f","system":"Alpine Linux v3.21","system_id":"alpine","version":"3.21.3","state":"read","read_at":"'"$NOW"'","late_at":"'"$NOW"'","late":[{"provider":"apk","name":"busybox","current":"1.37.0-r12","target":"1.37.0-r20"},{"provider":"apk","name":"libcrypto3","current":"3.3.2-r4","target":"3.3.9-r0","security":true,"cves":["CVE-2026-0001"],"severity":"important"}],"packages":[{"kind":"apk","name":"alpine-baselayout","version":"3.6.8-r1"},{"kind":"apk","name":"busybox","version":"1.37.0-r12"},{"kind":"apk","name":"libcrypto3","version":"3.3.2-r4"},{"kind":"apk","name":"libssl3","version":"3.3.2-r4"},{"kind":"apk","name":"musl","version":"1.2.5-r8"},{"kind":"apk","name":"tzdata","version":"2025a-r0"},{"kind":"apk","name":"zlib","version":"1.3.1-r2"}]},{"name":"db","id":"d51e7a2c9f04d51e7a2c9f04d51e7a2c9f04d51e7a2c9f04d51e7a2c9f04d51e","image":"postgres:17","image_id":"sha256:84c0e19b3a6d84c0e19b3a6d84c0e19b3a6d84c0e19b3a6d84c0e19b3a6d84c0","system":"Debian GNU/Linux 12 (bookworm)","system_id":"debian","version":"12","state":"read","read_at":"'"$NOW"'","packages":[{"kind":"apt","name":"base-files","version":"12.4+deb12u10"},{"kind":"apt","name":"bash","version":"5.2.15-2+b7"},{"kind":"apt","name":"ca-certificates","version":"20230311"},{"kind":"apt","name":"gosu","version":"1.17"},{"kind":"apt","name":"libc6","version":"2.36-9+deb12u10"},{"kind":"apt","name":"libssl3","version":"3.0.15-1~deb12u1"},{"kind":"apt","name":"locales","version":"2.36-9+deb12u10"},{"kind":"apt","name":"openssl","version":"3.0.15-1~deb12u1"},{"kind":"apt","name":"postgresql-17","version":"17.4-1.pgdg120+2"},{"kind":"apt","name":"postgresql-client-17","version":"17.4-1.pgdg120+2"},{"kind":"apt","name":"postgresql-common","version":"274.pgdg120+1"},{"kind":"apt","name":"tzdata","version":"2025b-0+deb12u1"},{"kind":"apt","name":"zlib1g","version":"1:1.2.13.dfsg-1"}]}]}'

api "$WEB" report '{"hostname":"web-01","asset":{"maker":"Dell Inc.","model":"PowerEdge R350","serial":"7XK2M04","firmware":"1.9.2 03/11/2026","system":"Ubuntu 24.04.4 LTS","system_id":"ubuntu","version":"24.04","kernel":"Linux 6.8.0-48-generic","cpu":"Intel Xeon E-2378","cores":16,"memory_mb":32100,"disks":[{"name":"sda","gb":447},{"name":"sdb","gb":447}],"nets":[{"name":"eno1","mac":"00:00:5e:00:53:11","addrs":["192.0.2.11/24"]}]},"software":[{"kind":"apt","name":"openssl","version":"3.0.13-0ubuntu3.5"},{"kind":"apt","name":"curl","version":"8.5.0-2ubuntu10.6"},{"kind":"apt","name":"nginx","version":"1.24.0-2ubuntu7.5"},{"kind":"apt","name":"tzdata","version":"2025a-0ubuntu0.24.04"},{"kind":"apt","name":"openssh-server","version":"1:9.6p1-3ubuntu13.8"},{"kind":"snap","name":"lxd","version":"5.21.3"}],"compliance":{"catalog":"linux-1","results":['"$S_WEB"']},"os":"linux","arch":"amd64","agent":"demo","interval":3600,"reboot_required":true,"providers":["container","apt"],"inside":'"$INSIDE_WEB"',"updates":[
{"provider":"apt","name":"openssl","current":"3.0.13-0ubuntu3.5","target":"3.0.13-0ubuntu3.6","security":true,"cves":["CVE-2024-4741","CVE-2024-5535"]},
{"provider":"apt","name":"curl","current":"8.5.0-2ubuntu10.6","target":"8.5.0-2ubuntu10.7","security":true,"cves":["CVE-2024-2398"]},
{"provider":"apt","name":"tzdata","current":"2025a-0ubuntu0.24.04","target":"2025b-0ubuntu0.24.04"},
{"provider":"container","name":"proxy","current":"nginx:alpine (5e1bcd7a9c10)","target":"a3f9c21d04be"},
{"provider":"container","name":"paste","current":"paste/app:stable (e3547da54e43)","blocked":"pinned by digest; the pin has to be moved by hand"},
{"provider":"apt","name":"linux-image-generic","current":"6.8.0-48.48","target":"6.8.0-50.51","blocked":"kept back: installing it would add or remove other packages"},
{"provider":"apt","name":"postfix","current":"3.8.6-1build2","blocked":"dpkg has this package as half-configured: its installation did not finish. On the machine: dpkg --configure -a, and read what it prints","unfinished":true}]}' >/dev/null
api "$DB" report '{"hostname":"db-01","asset":{"maker":"VMware, Inc.","model":"VMware20,1","virtual":"vmware","system":"Rocky Linux 9.4 (Blue Onyx)","system_id":"rocky","version":"9.4","kernel":"Linux 5.14.0-503.el9.x86_64","cpu":"Intel Xeon Gold 6330","cores":4,"memory_mb":16000,"disks":[{"name":"sda","gb":60},{"name":"sdb","gb":500}],"nets":[{"name":"ens192","mac":"00:00:5e:00:53:12","addrs":["192.0.2.12/24"]}]},"software":[{"kind":"rpm","name":"openssl","version":"3.2.2-6.el9"},{"kind":"rpm","name":"openssl-libs","version":"3.2.2-6.el9"},{"kind":"rpm","name":"curl","version":"7.76.1-31.el9"},{"kind":"rpm","name":"postgresql-server","version":"16.4-1.el9"},{"kind":"rpm","name":"kernel-core","version":"5.14.0-503.el9"},{"kind":"rpm","name":"openssh-server","version":"8.7p1-43.el9"}],"compliance":{"catalog":"linux-1","results":['"$S_DB"']},"os":"linux","arch":"amd64","agent":"demo","interval":3600,"providers":["dnf"],"updates":[
{"provider":"dnf","name":"openssl-libs.x86_64","current":"1:3.2.2-6.el9","target":"1:3.2.2-9.el9","security":true,"cves":["CVE-2024-5535","CVE-2024-6119"],"severity":"important"},
{"provider":"dnf","name":"curl.x86_64","current":"7.76.1-31.el9","target":"7.76.1-35.el9","security":true,"cves":["CVE-2024-2398"],"severity":"moderate"},
{"provider":"dnf","name":"kernel-core.x86_64","current":"5.14.0-503.el9","target":"5.14.0-570.el9","security":true,"cves":["CVE-2024-26925","CVE-2024-36971","CVE-2024-41090"],"severity":"critical"},
{"provider":"dnf","name":"tzdata.noarch","current":"2025a-1.el9","target":"2025b-1.el9"}]}' >/dev/null
api "$WIN" report '{"hostname":"build-win","asset":{"maker":"LENOVO","model":"ThinkStation P3 Tiny","serial":"PG04ABCD","firmware":"M4YKT25A 2026-02-08","system":"Microsoft Windows 11 Pro","system_id":"windows","version":"10.0.26100","kernel":"Windows NT 10.0.26100","cpu":"Intel Core i7-13700T","cores":24,"memory_mb":32500,"disks":[{"name":"Samsung_SSD_990","gb":932}],"nets":[{"name":"Ethernet","mac":"00:00:5e:00:53:13","addrs":["192.0.2.13/24"]}]},"software":[{"kind":"windows","name":"Git","version":"2.50.0"},{"kind":"windows","name":"PostgreSQL 16","version":"16.4"},{"kind":"windows","name":"7-Zip 24.08 (x64)","version":"24.08"},{"kind":"windows","name":"Microsoft Visual Studio Build Tools 2022","version":"17.11.5"}],"compliance":{"catalog":"windows-1","results":['"$S_WIN"']},"os":"windows","arch":"amd64","agent":"demo","interval":3600,"providers":["windows-update","winget"],"updates":[
{"provider":"windows-update","name":"2026-09 Cumulative Update for Windows 11 (KB5099999)","target":"KB5099999","security":true},
{"provider":"winget","name":"Git.Git","current":"2.50.0","target":"2.51.1"},
{"provider":"winget","name":"PostgreSQL.PostgreSQL.16","current":"16.4","target":"17.0"}]}' >/dev/null
api "$NAS" report '{"hostname":"attic-nas","asset":{"maker":"Raspberry Pi Foundation","model":"Raspberry Pi 4 Model B Rev 1.5","system":"Debian GNU/Linux 12 (bookworm)","system_id":"debian","version":"12","kernel":"Linux 6.6.51+rpt-rpi-v8","cpu":"Cortex-A72","cores":4,"memory_mb":7800,"disks":[{"name":"mmcblk0","gb":60},{"name":"sda","gb":3726}],"nets":[{"name":"eth0","mac":"00:00:5e:00:53:14","addrs":["192.0.2.14/24"]}]},"software":[{"kind":"apt","name":"openssl","version":"3.0.15-1~deb12u1"},{"kind":"apt","name":"curl","version":"7.88.1-10+deb12u8"},{"kind":"apt","name":"samba","version":"2:4.17.12+dfsg-0+deb12u1"},{"kind":"snap","name":"core22","version":"20250210"}],"compliance":{"catalog":"linux-1","results":['"$S_NAS"']},"os":"linux","arch":"arm64","agent":"demo","interval":3600,"providers":["apt","snap"],"updates":[]}' >/dev/null
api "$BSD" report '{"hostname":"bsd-gw","asset":{"maker":"Protectli","model":"VP2420","serial":"VP24201234","firmware":"v0.9.3","system":"FreeBSD 15.0-RELEASE","system_id":"freebsd","version":"15.0","kernel":"FreeBSD 15.0-RELEASE","cpu":"Intel Celeron J6412","cores":4,"memory_mb":8000,"disks":[{"name":"ada0","gb":119}],"nets":[{"name":"igc0","mac":"00:00:5e:00:53:15","addrs":["192.0.2.1/24"]}]},"software":[{"kind":"pkg","name":"curl","version":"8.14.1"},{"kind":"pkg","name":"openssl","version":"3.5.1,1"},{"kind":"pkg","name":"FreeBSD-clibs","version":"15.0"},{"kind":"pkg","name":"unbound","version":"1.23.0"}],"compliance":{"catalog":"freebsd-1","results":['"$S_BSD"']},"os":"freebsd","arch":"amd64","agent":"demo","interval":3600,"providers":["pkg"],"updates":[
{"provider":"pkg","name":"curl","current":"8.14.1","target":"8.16.0"},
{"provider":"pkg","name":"FreeBSD-clibs","current":"15.0","target":"15.0p14"}]}' >/dev/null
api "$ARCH" report '{"hostname":"dev-arch","asset":{"maker":"Framework","model":"Laptop 13 (AMD Ryzen 7040Series)","serial":"FRANDACP0123","firmware":"03.09 2025-11-20","system":"Arch Linux","system_id":"arch","kernel":"Linux 7.2.8-arch1-1","cpu":"AMD Ryzen 7 7840U","cores":16,"memory_mb":31400,"disks":[{"name":"nvme0n1","gb":932}],"nets":[{"name":"wlan0","mac":"00:00:5e:00:53:16","addrs":["192.0.2.86/24"]}]},"software":[{"kind":"pacman","name":"linux","version":"7.2.8.arch1-1"},{"kind":"pacman","name":"openssl","version":"3.5.3-1"},{"kind":"pacman","name":"curl","version":"8.16.0-1"},{"kind":"pacman","name":"docker","version":"1:28.4.0-1"},{"kind":"flatpak","name":"org.mozilla.firefox","version":"143.0"}],"os":"linux","arch":"amd64","agent":"demo","interval":3600,"providers":["container","pacman","flatpak"],"inside":'"$INSIDE_ARCH"',"updates":[
{"provider":"pacman","name":"linux","current":"7.1.3.arch1-3","target":"7.2.9.arch1-1"},
{"provider":"pacman","name":"openssl","current":"3.5.1-1","target":"3.5.4-1"}]}' >/dev/null

# Scripts, tags, accounts.
form /scripts -d name=drain-node --data-urlencode 'body=echo "taking this machine out of the pool"' -d shell=sh >/dev/null
form /scripts -d name=health-check --data-urlencode 'body=curl -fsS http://localhost/health' -d shell=sh >/dev/null
DRAIN=$(curl -s -b "$JAR" $URL/scripts | sed -n 's/.*href="\/scripts?edit=\([0-9a-f]*\)">drain-node<.*/\1/p' | head -1)
form /tags -d name=production -d kind=manual >/dev/null
form /tags -d name=canary -d kind=manual >/dev/null
form "/devices/${WEB%.*}/tags" -d tag=production -d tag=canary >/dev/null
form "/devices/${DB%.*}/tags" -d tag=production >/dev/null
form /accounts -d name=alex -d role=operator -d 'password=demo-password-123' >/dev/null
form /accounts -d name=sam -d role=viewer -d 'password=demo-password-123' >/dev/null
# An admin with a name of their own, whom the README's pictures are taken as.
form /accounts -d name=morgan -d role=admin -d 'password=demo-password-123' -d email=morgan@example.com >/dev/null
MJAR=$DIR/morgan
curl -s -o /dev/null -c "$MJAR" -d name=morgan -d token=demo-password-123 $URL/login
MC=$(curl -s -b "$MJAR" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -o /dev/null -b "$MJAR" -d "csrf=$MC" --data-urlencode 'display=Morgan Reyes' -d email=morgan@example.com $URL/account/profile
curl -s -o /dev/null -b "$MJAR" -d "csrf=$MC" $URL/logout

# A job that ran and finished, with what it installed.
JOB=$(form /jobs -d 'title=Security fixes on web-01' -d "device=${WEB%.*}" -d mode=security -d when=now -d reboot=if-required -d "pre_script=$DRAIN")
T=$(ask "$WEB")
api "$WEB" result "{\"id\":\"$T\",\"state\":\"done\",\"results\":[
{\"kind\":\"script\",\"name\":\"drain-node\",\"status\":\"ok\",\"output\":\"taking this machine out of the pool\"},
{\"kind\":\"apply\",\"name\":\"Install security fixes\",\"status\":\"ok\",\"items\":[
{\"provider\":\"apt\",\"name\":\"libssl3\",\"from\":\"3.0.13-0ubuntu3.4\",\"to\":\"3.0.13-0ubuntu3.5\",\"status\":\"installed\"},
{\"provider\":\"apt\",\"name\":\"libc6\",\"from\":\"2.39-0ubuntu8.4\",\"to\":\"2.39-0ubuntu8.5\",\"status\":\"installed\"}]},
{\"kind\":\"reboot\",\"name\":\"Restart if required\",\"status\":\"ok\",\"output\":\"No restart is required.\"}]}" >/dev/null

# A job on a schedule, and a roll-out that is part of the way through.
form /jobs -d 'title=Nightly security fixes' -d tag=production -d mode=security -d when=recurring -d 'cron=0 3 * * *' -d reboot=if-required -d window=120 -d rollout=canary >/dev/null
# Two policies: one that patches the routine security fixes by itself every
# night, and one that does everything else on a Sunday after somebody agrees.
POLICY=$(form /jobs -d policy=1 -d 'title=Routine security fixes, every night' -d tag=linux -d tag=windows -d mode=security -d only=routine -d 'cron=0 3 * * *' -d min_age=0 -d reboot=never -d window=180 --data-urlencode 'exclude=postgresql*')
form /jobs -d policy=1 -d 'title=Everything else, Sundays, with approval' -d tag=production -d mode=all -d 'cron=0 4 * * 0' -d min_age=7 -d approve=on -d reboot=if-required -d window=240 -d rollout=canary >/dev/null
ROLL=$(form /jobs -d 'title=Patch the Linux machines, one at a time' -d tag=linux -d mode=all -d when=now -d reboot=never -d rollout=serial)
T=$(ask "$NAS")
api "$NAS" result "{\"id\":\"$T\",\"state\":\"done\",\"results\":[{\"kind\":\"apply\",\"name\":\"Install everything pending\",\"status\":\"ok\",\"output\":\"Nothing to install.\"}]}" >/dev/null
ask "$DB" >/dev/null

echo "portal: $URL (listening on $LISTEN)  pid $PID"
# The rings every device is in, put on the devices the way a person would
# from the Devices page: ticked, then tagged. Every demo has them, so that
# the Dashboard counts by a group of tags that reporting devices carry; the
# made-up past below also holds a ring no device is in any more.
for tag in ring:canary ring:broad; do
	form /tags --data-urlencode "name=$tag" -d kind=manual >/dev/null
done
form /devices/do -d do=tag-on --data-urlencode name=ring:canary -d "device=${WEB%.*}" -d "device=${ARCH%.*}" >/dev/null
form /devices/do -d do=tag-on --data-urlencode name=ring:broad -d "device=${DB%.*}" -d "device=${WIN%.*}" -d "device=${NAS%.*}" -d "device=${BSD%.*}" >/dev/null
# Two roles beside the built-in ones, three rules about software, the
# sites as a second group of tags and two reports, when PB_DEMO_ROLES is
# set: for the README's pictures. The browser tests start from the built-in
# three roles, no rule, one group of tags (the rings) and no report.
if [ -n "${PB_DEMO_ROLES:-}" ]; then
form /roles -d name=patcher --data-urlencode 'about=Installs updates and restarts, and reads the rest. No scripts, no jobs of its own.' \
	-d p_devices=write -d p_install=write -d p_restart=write -d p_jobs=read -d p_inventory=read -d p_vulnerabilities=read \
	-d p_tags=read -d p_activity=read -d p_overview=read >/dev/null
form /roles -d name=auditor --data-urlencode 'about=Reads everything, the logs included, and changes nothing.' \
	-d p_devices=read -d p_scripts=read -d p_jobs=read -d p_inventory=read -d p_vulnerabilities=read -d p_tags=read \
	-d p_activity=read -d p_overview=read -d p_logs=read >/dev/null
form /settings/rules --data-urlencode 'name=No telnet anywhere' --data-urlencode 'pattern=telnet*' -d must=absent >/dev/null
form /settings/rules -d kind=apt -d pattern=openssl -d must=atleast --data-urlencode 'version=3.0.13-0ubuntu3.6' >/dev/null
form /settings/rules --data-urlencode 'name=curl on every machine' -d pattern=curl -d must=present >/dev/null
# The sites, put on the devices the way a person would from the Devices
# page: ticked, then tagged.
for tag in site:berlin site:lisbon site:austin; do
	form /tags --data-urlencode "name=$tag" -d kind=manual >/dev/null
done
form /devices/do -d do=tag-on --data-urlencode name=site:berlin -d "device=${WEB%.*}" -d "device=${DB%.*}" -d "device=${ARCH%.*}" >/dev/null
form /devices/do -d do=tag-on --data-urlencode name=site:lisbon -d "device=${WIN%.*}" -d "device=${NAS%.*}" >/dev/null
form /devices/do -d do=tag-on --data-urlencode name=site:austin -d "device=${BSD%.*}" >/dev/null
# Reports are an account's own, so morgan sets them up, and has one made.
curl -s -o /dev/null -c "$MJAR" -d name=morgan -d token=demo-password-123 $URL/login
MC=$(curl -s -b "$MJAR" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -o /dev/null -b "$MJAR" -d "csrf=$MC" --data-urlencode 'name=Pending patches, weekly' -d 'of=/patches|' -d every=week -d weekday=1 -d hour=6 -d keep=8 $URL/reports
curl -s -o /dev/null -b "$MJAR" -d "csrf=$MC" --data-urlencode 'name=End of support, monthly' -d 'of=/support|' -d every=month -d day=1 -d hour=7 -d keep=12 $URL/reports
for id in $(curl -s -b "$MJAR" $URL/reports | sed -n 's/.*action="\/reports\/\([0-9a-f]*\)\/now".*/\1/p'); do
	curl -s -o /dev/null -b "$MJAR" -d "csrf=$MC" "$URL/reports/$id/now"
done
curl -s -o /dev/null -b "$MJAR" -d "csrf=$MC" $URL/logout
fi
# The Dashboards page shows how things stood day by day, and a portal just
# started has one day. A database this script made is given a made-up past.
[ -z "$MADE" ] || "$PB" portal test-database past "$PATCHBREECH_DATABASE" >/dev/null || echo "demo.sh: the made-up past could not be written"
echo "administrator token file: $DIR/data/admin-token"
echo "a finished job: $URL$JOB"
echo "a roll-out under way: $URL$ROLL"
echo "a policy: $URL$POLICY"
echo "accounts: morgan (admin), alex (operator) and sam (viewer), password demo-password-123"
[ -z "$MADE" ] || echo "database: $MADE (made for this demo; remove it with: $PB portal test-database drop $MADE)"
