// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import (
	"runtime"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// What a machine's own service manager is given to keep one part of
// patchbreech running: the agent, the gateway or the portal, started when
// the machine starts and started again when it stops.
//
// Each of these makes the text of one definition and nothing else, so that
// a test can read it. The part is "agent", "gateway" or "portal"; the
// service is named patchbreech-<part> everywhere but on FreeBSD, whose
// names may not hold a hyphen.

// serviceName is what the service is called.
func serviceName(part string) string { return "patchbreech-" + part }

// systemdWord writes one argument for an ExecStart line: in double quotes,
// with what systemd would read as its own (a backslash, a quote, a percent
// sign for a specifier, a dollar sign for a variable) written out.
func systemdWord(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`)
	return `"` + r.Replace(s) + `"`
}

// systemdUnit is the unit for systemd: started after the network is up,
// started again ten seconds after it stops, whatever the reason.
func systemdUnit(part, bin string, args []string) string {
	words := []string{systemdWord(bin), part}
	for _, a := range args {
		words = append(words, systemdWord(a))
	}
	return `[Unit]
Description=patchbreech ` + part + `
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=` + strings.Join(words, " ") + `
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
`
}

// openrcScript is the service script for OpenRC, which Alpine uses: its
// own supervisor keeps the program running.
func openrcScript(part, bin string, args []string) string {
	return `#!/sbin/openrc-run
description="patchbreech ` + part + `"
supervisor=supervise-daemon
command=` + hostos.ShellWord(bin) + `
command_args=` + hostos.ShellWord(hostos.ShellWords(append([]string{part}, args...))) + `
respawn_delay=10
respawn_max=0
output_log=/var/log/` + serviceName(part) + `.log
error_log=/var/log/` + serviceName(part) + `.log

depend() {
	need net
	after firewall
}
`
}

// procdScript is the service script for procd, which OpenWrt uses. An upgrade
// of OpenWrt carries over settings and not programs, so the script finds
// itself without one afterward and fetches it from the portal, over the same
// trust the agent has in it.
func procdScript(part, bin string, args []string) string {
	portal, _ := flagOf(args, "portal")
	trust := ""
	if ca, given := flagOf(args, "ca"); given {
		trust = "--ca-certificate=" + hostos.ShellWord(ca) + " "
	}
	return `#!/bin/sh /etc/rc.common
# patchbreech ` + part + `
START=95
STOP=10
USE_PROCD=1
BIN=` + hostos.ShellWord(bin) + `
PORTAL=` + hostos.ShellWord(strings.TrimRight(portal, "/")) + `
NAME=patchbreech-linux-` + runtime.GOARCH + `

start_service() {
	procd_open_instance
	procd_set_param command /bin/sh /etc/init.d/` + serviceName(part) + ` run
	procd_set_param respawn 3600 10 0
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_close_instance
}

# What procd runs: the program, which an upgrade of the system leaves behind.
# It runs this file as a plain script and not through rc.common, which takes a
# lock the program would hold: every later command to the service would wait.
run() {
	[ -x "$BIN" ] || fetch || { sleep "${PATCHBREECH_WAIT:-50}"; exit 1; }
	exec "$BIN" ` + hostos.ShellWords(append([]string{part}, args...)) + `
}

fetch() {
	[ -n "$PORTAL" ] || { echo "patchbreech: $BIN is not there, and this part has no portal to fetch it from. Put it back by hand."; return 1; }
	echo "patchbreech: $BIN is not there, as after an upgrade of the system. Fetching it from $PORTAL"
	rm -f "$BIN.new"
	want=$(wget -q ` + trust + `-O - "$PORTAL/download/sha256sums" | sed -n "s/  $NAME\$//p")
	[ -n "$want" ] && wget -q ` + trust + `-O "$BIN.new" "$PORTAL/download/$NAME" || {
		rm -f "$BIN.new"
		echo "patchbreech: the portal did not give $NAME. Trying again in a minute."
		return 1
	}
	[ "$(sha256sum <"$BIN.new" | cut -d' ' -f1)" = "$want" ] || {
		rm -f "$BIN.new"
		echo "patchbreech: what came is not what the portal says it hands out. Trying again in a minute."
		return 1
	}
	chmod 755 "$BIN.new" && mv "$BIN.new" "$BIN"
}

[ "$1" != run ] || run
`
}

// procdKeep is the list an upgrade of OpenWrt reads to know what to carry over
// into the new system: sysupgrade takes every file under the paths that stand
// in /lib/upgrade/keep.d, which is where OpenWrt's own packages say it. The
// list names itself, or the upgrade after the next one would not find it. The
// program is not in it: the archive goes to a small boot partition on some
// devices, and one that does not fit there is cut short, with the owner's own
// settings in it.
func procdKeep(part string, args []string) (file, text string) {
	name := serviceName(part)
	file = "/lib/upgrade/keep.d/" + name
	kept := []string{file, "/etc/init.d/" + name, "/etc/rc.d/S95" + name, "/etc/rc.d/K10" + name, openwrtData}
	for _, option := range []string{"state", "ca", "targets"} {
		if path, given := flagOf(args, option); given && !strings.HasPrefix(path, openwrtData+"/") {
			kept = append(kept, path)
		}
	}
	return file, strings.Join(kept, "\n") + "\n"
}

// rcdName is the service's name on FreeBSD.
func rcdName(part string) string { return "patchbreech_" + part }

// rcdScript is the service script for FreeBSD's rc.d: daemon(8) keeps the
// program running and starts it again ten seconds after it stops; -f has
// it let go of what started it, without which whoever starts the service
// waits for it to end. rc.subr
// reads command_args back as a shell does, once, so it is one word here
// that holds the words: nothing in an argument is read as the script's own.
func rcdScript(part, bin string, args []string) string {
	name := rcdName(part)
	words := "-f -r -R 10 -P /var/run/" + name + ".pid -o /var/log/" + name + ".log " + hostos.ShellWords(append([]string{bin, part}, args...))
	return `#!/bin/sh
# PROVIDE: ` + name + `
# REQUIRE: NETWORKING DAEMON
# KEYWORD: shutdown

. /etc/rc.subr

name="` + name + `"
rcvar="` + name + `_enable"
pidfile="/var/run/${name}.pid"
command="/usr/sbin/daemon"
command_args=` + hostos.ShellWord(words) + `

load_rc_config $name
: ${` + name + `_enable:="NO"}
run_rc_command "$1"
`
}

// openbsdScript is the service script for OpenBSD's rc.d (rc.d(8),
// rc.subr(8)). The framework runs daemon_flags through a shell once more, and
// puts the program in the background itself ("rc_bg"); what it prints goes to
// the system log. OpenBSD does not start a service again when it stops.
func openbsdScript(part, bin string, args []string) string {
	return `#!/bin/ksh

daemon=` + hostos.ShellWord(bin) + `
daemon_flags=` + hostos.ShellWord(hostos.ShellWords(append([]string{part}, args...))) + `
daemon_logger="daemon.info"

. /etc/rc.d/rc.subr

pexp="${daemon} ` + part + `.*"
rc_bg=YES
rc_reload=NO

rc_cmd $1
`
}

// netbsdScript is the service script for NetBSD's rc.d (rc.subr(8)). NetBSD
// has nothing that puts a program in the background and watches it, so the
// script does the first and the program is not started again when it stops.
func netbsdScript(part, bin string, args []string) string {
	name := rcdName(part)
	return `#!/bin/sh
# PROVIDE: ` + name + `
# REQUIRE: DAEMON
# KEYWORD: shutdown

$_rc_subr_loaded . /etc/rc.subr

name="` + name + `"
rcvar=$name
pidfile="/var/run/` + name + `.pid"
command=` + hostos.ShellWord(bin) + `
start_cmd="` + name + `_start"

` + name + `_start()
{
	nohup ` + hostos.ShellWords(append([]string{bin, part}, args...)) + ` >>/var/log/` + name + `.log 2>&1 &
	echo $! >"$pidfile"
}

load_rc_config $name
run_rc_command "$1"
`
}

// rcConfAdd and rcConfDrop turn a service on and off in /etc/rc.conf, on the
// systems that have no command for it. The line is $0, never part of the
// script.
func rcConfAdd(line string) []string {
	return []string{"sh", "-c", `grep -qxF "$0" /etc/rc.conf 2>/dev/null || printf '%s\n' "$0" >>/etc/rc.conf`, line}
}

func rcConfDrop(name string) []string {
	return []string{"sh", "-c", `grep -v "^$0=" /etc/rc.conf >/etc/rc.conf.new; cat /etc/rc.conf.new >/etc/rc.conf; rm /etc/rc.conf.new`, name}
}

// runitScript is the "run" file of a runit service, which Void Linux uses:
// the program stays in the foreground and runit starts it again when it stops.
func runitScript(part, bin string, args []string) string {
	return `#!/bin/sh
exec >>/var/log/` + serviceName(part) + `.log 2>&1
exec ` + hostos.ShellWords(append([]string{bin, part}, args...)) + `
`
}

// slackwareScript is a script for /etc/rc.d, as Slackware's own are written.
// Slackware does not start a service again when it stops.
func slackwareScript(part, bin string, args []string) string {
	name := rcdName(part)
	return `#!/bin/sh
# patchbreech ` + part + `
PIDFILE=/var/run/` + name + `.pid

start() {
	nohup ` + hostos.ShellWords(append([]string{bin, part}, args...)) + ` >>/var/log/` + name + `.log 2>&1 &
	echo $! >"$PIDFILE"
}

stop() {
	[ ! -f "$PIDFILE" ] || { kill "$(cat "$PIDFILE")" 2>/dev/null; rm -f "$PIDFILE"; }
}

case "$1" in
start) start ;;
stop) stop ;;
restart) stop; sleep 1; start ;;
*) echo "usage: $0 start|stop|restart" >&2; exit 1 ;;
esac
`
}

// smfManifest is the manifest of an SMF service (service_bundle.dtd.1,
// smf_method(7)). SMF hands the start command to a shell and reads "%" in it
// as the start of a token of its own, so a percent sign is doubled. The
// service is started again if it stops.
func smfManifest(part, bin string, args []string) string {
	name := serviceName(part)
	xml := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace
	start := xml(strings.ReplaceAll(hostos.ShellWords(append([]string{bin, part}, args...)), "%", "%%") + " >>/var/log/" + name + ".log 2>&1 &")
	return `<?xml version="1.0"?>
<!DOCTYPE service_bundle SYSTEM "/usr/share/lib/xml/dtd/service_bundle.dtd.1">
<service_bundle type="manifest" name="` + name + `">
  <service name="site/` + name + `" type="service" version="1">
    <create_default_instance enabled="false"/>
    <single_instance/>
    <dependency name="network" grouping="require_all" restart_on="none" type="service">
      <service_fmri value="svc:/milestone/network:default"/>
    </dependency>
    <exec_method type="method" name="start" exec="` + start + `" timeout_seconds="60"/>
    <exec_method type="method" name="stop" exec=":kill" timeout_seconds="60"/>
    <stability value="Unstable"/>
  </service>
</service_bundle>
`
}

// windowsWord writes one argument as a Windows program reads its command
// line: in double quotes, a quote inside written with a backslash and the
// backslashes before a quote doubled.
func windowsWord(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for _, c := range s {
		switch c {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes*2+1))
			slashes = 0
		default:
			b.WriteString(strings.Repeat(`\`, slashes))
			slashes = 0
		}
		if c != '\\' {
			b.WriteRune(c)
		}
	}
	b.WriteString(strings.Repeat(`\`, slashes*2))
	b.WriteByte('"')
	return b.String()
}

// windowsLine is a command line as Windows keeps one for a service: the
// program in quotes, the part, and each argument written as a Windows
// program reads its command line.
func windowsLine(bin, part string, args []string) string {
	words := []string{windowsWord(bin), part}
	for _, a := range args {
		words = append(words, windowsWord(a))
	}
	return strings.Join(words, " ")
}
