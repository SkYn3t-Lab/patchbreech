// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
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

// shellWord writes one argument so that sh reads it back as it was.
func shellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=,@+") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellWords writes arguments for sh, a space between.
func shellWords(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = shellWord(a)
	}
	return strings.Join(out, " ")
}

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
command=` + shellWord(bin) + `
command_args=` + shellWord(shellWords(append([]string{part}, args...))) + `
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

// procdScript is the service script for procd, which OpenWrt uses.
func procdScript(part, bin string, args []string) string {
	return `#!/bin/sh /etc/rc.common
# patchbreech ` + part + `
START=95
STOP=10
USE_PROCD=1

start_service() {
	procd_open_instance
	procd_set_param command ` + shellWords(append([]string{bin, part}, args...)) + `
	procd_set_param respawn 3600 10 0
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_close_instance
}
`
}

// rcdName is the service's name on FreeBSD.
func rcdName(part string) string { return "patchbreech_" + part }

// rcdScript is the service script for FreeBSD's rc.d: daemon(8) keeps the
// program running and starts it again ten seconds after it stops. rc.subr
// reads command_args back as a shell does, once, so it is one word here
// that holds the words: nothing in an argument is read as the script's own.
func rcdScript(part, bin string, args []string) string {
	name := rcdName(part)
	words := "-r -R 10 -P /var/run/" + name + ".pid -o /var/log/" + name + ".log " + shellWords(append([]string{bin, part}, args...))
	return `#!/bin/sh
# PROVIDE: ` + name + `
# REQUIRE: NETWORKING DAEMON
# KEYWORD: shutdown

. /etc/rc.subr

name="` + name + `"
rcvar="` + name + `_enable"
pidfile="/var/run/${name}.pid"
command="/usr/sbin/daemon"
command_args=` + shellWord(words) + `

load_rc_config $name
: ${` + name + `_enable:="NO"}
run_rc_command "$1"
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

// taskXML is the scheduled task for Windows: run as the system account
// when the machine starts, never stopped for running long, started again a
// minute after it stops.
func taskXML(part, bin string, args []string) string {
	words := []string{part}
	for _, a := range args {
		words = append(words, windowsWord(a))
	}
	x := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>patchbreech ` + part + `</Description>
  </RegistrationInfo>
  <Triggers>
    <BootTrigger>
      <Enabled>true</Enabled>
    </BootTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>S-1-5-18</UserId>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
    <Enabled>true</Enabled>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + x.Replace(bin) + `</Command>
      <Arguments>` + x.Replace(strings.Join(words, " ")) + `</Arguments>
    </Exec>
  </Actions>
</Task>
`
}
