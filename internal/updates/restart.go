// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

// RestartCheck is a shell script that prints "restart" when a Linux or BSD
// machine has to be restarted to finish earlier updates. It is one script,
// run the same way on the machine an agent is on and on a device an agent
// looks after, and it asks each system in that system's own way:
//
//   - Debian and Ubuntu leave a file when a package asks for a restart.
//   - SUSE leaves a different file.
//   - Red Hat's family has a tool that says so in words. Its exit status is
//     not used, because a machine without the tool gives the same status.
//   - Where the kernel's own modules have been replaced by an upgrade, as
//     on Arch and Alpine, the running kernel can no longer load any, which
//     only a restart cures. A machine with no module folder at all, such as
//     a container, is not judged this way.
//   - Red Hat's family keeps old kernels, so there the newest installed
//     kernel is compared with the one that is running. Only a line that
//     names a kernel package counts: on a system that has none by that
//     name, the query answers with a sentence saying so.
//   - FreeBSD names the kernel on disk and the kernel that is running.
//   - OpenBSD's syspatch keeps the files it replaced, in a list written when
//     the patch was installed. One newer than the last start that holds
//     kernel files means the running kernel is the old one.
//   - illumos and Solaris install into a new boot environment, which beadm
//     marks as the one of the next start ("R") while the machine still runs
//     on another ("N").
//   - NixOS and Guix System keep the system that was started beside the one
//     that is set up: a different kernel means a restart.
//   - TrueNAS's middleware says so itself after an update.
//   - XCP-ng reports nothing, and its maker advises a restart after every
//     update, so a package installed since the last start is one.
//   - Slackware's tool notes what was replaced that needs a restart, in a
//     folder that is emptied at each start.
const RestartCheck = `if [ -e /var/run/reboot-required ] || [ -e /run/reboot-needed ]; then echo restart; exit 0; fi
[ -s /var/run/needs_restarting ] && { echo restart; exit 0; }
if [ "$(uname -s)" = SunOS ]; then beadm list -H 2>/dev/null | awk -F';' '$3 ~ /R/ && $3 !~ /N/ {f=1} END {exit !f}' && echo restart; exit 0; fi
if command -v midclt >/dev/null 2>&1; then { midclt call update.status || midclt call update.check_available; } 2>/dev/null | grep -qE 'EREBOOTREQUIRED|REBOOT_REQUIRED' && echo restart; exit 0; fi
if [ -e /run/booted-system/kernel ]; then new=/nix/var/nix/profiles/system; [ -e $new ] || new=/run/current-system; for f in kernel initrd kernel-modules; do [ "$(readlink -f /run/booted-system/$f)" = "$(readlink -f $new/$f)" ] || { echo restart; exit 0; }; done; exit 0; fi
if [ -e /etc/xensource-inventory ]; then [ "$(rpm -qa --qf '%{INSTALLTIME}\n' | sort -n | tail -1)" -gt "$(sed -n 's/^btime //p' /proc/stat)" ] && echo restart; exit 0; fi
if [ "$(uname -s)" = OpenBSD ]; then for f in /var/syspatch/*/rollback.tgz; do [ "$f" -nt /var/run/dmesg.boot ] && tar -tzf "$f" 2>/dev/null | grep -q usr/share/relink/kernel && { echo restart; exit 0; }; done; exit 0; fi
if command -v freebsd-version >/dev/null 2>&1; then [ "$(freebsd-version -k)" != "$(freebsd-version -r)" ] && echo restart; exit 0; fi
if command -v dnf >/dev/null 2>&1 && dnf -q needs-restarting -r 2>/dev/null | grep -q 'Reboot is required'; then echo restart; exit 0; fi
if [ -d /lib/modules ] && [ -n "$(ls /lib/modules 2>/dev/null)" ] && [ ! -d "/lib/modules/$(uname -r)" ]; then echo restart; exit 0; fi
if command -v rpm >/dev/null 2>&1; then newest=$(rpm -q --last kernel-core 2>/dev/null | grep '^kernel-core-' | head -1 | cut -d' ' -f1); [ -n "$newest" ] && [ "$newest" != "kernel-core-$(uname -r)" ] && echo restart; fi
exit 0`
