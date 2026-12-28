// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import (
	"encoding/xml"
	"strings"
)

// macOS keeps services running with launchd, which reads a property list
// for each from /Library/LaunchDaemons and runs it as root.

// launchdLabel is what launchd knows a part by.
func launchdLabel(part string) string { return "com.patchbreech." + part }

// launchdFile is where a part's property list goes.
func launchdFile(part string) string {
	return "/Library/LaunchDaemons/" + launchdLabel(part) + ".plist"
}

// macData is where patchbreech keeps what it writes on macOS, which has
// no /var/lib.
const macData = "/Library/Application Support/patchbreech"

// launchdPlist is the property list for launchd: the program and what it
// is started with, each as a string of its own, so that nothing in an
// argument is read as anything else; started when the list is loaded, which
// is also at every start of the machine; and started again whenever it
// stops. What it prints goes to a file, because launchd keeps none of it.
func launchdPlist(part, bin string, args []string) string {
	word := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return "\t\t<string>" + b.String() + "</string>\n"
	}
	var words strings.Builder
	words.WriteString(word(bin) + word(part))
	for _, a := range args {
		words.WriteString(word(a))
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchdLabel(part) + `</string>
	<key>ProgramArguments</key>
	<array>
` + words.String() + `	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>StandardOutPath</key>
	<string>/var/log/` + serviceName(part) + `.log</string>
	<key>StandardErrorPath</key>
	<string>/var/log/` + serviceName(part) + `.log</string>
</dict>
</plist>
`
}

// launchdManager is how a part is made a service of launchd. A list that
// is loaded already has to be taken out before it is loaded again, and
// taking out one that is not loaded is an error that means nothing. The
// command returns while the old one is still ending, and launchd takes no new
// one until it is gone, so that is waited for, a minute at most.
var launchdManager = manager{
	Name: "launchd",
	File: launchdFile,
	Text: launchdPlist, Mode: 0o644,
	Start: func(part string) [][]string {
		return [][]string{
			{"sh", "-c", "launchctl bootout system/" + launchdLabel(part) + " 2>/dev/null; n=0; " +
				"while launchctl print system/" + launchdLabel(part) + " >/dev/null 2>&1 && [ $n -lt 60 ]; do n=$((n + 1)); sleep 1; done; exit 0"},
			{"launchctl", "bootstrap", "system", launchdFile(part)},
		}
	},
	Stop: func(part string) [][]string {
		return [][]string{{"launchctl", "bootout", "system/" + launchdLabel(part)}}
	},
}
