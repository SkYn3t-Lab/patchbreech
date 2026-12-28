// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/services"
)

// On macOS a part is made a service of launchd: a property list in the
// folder launchd reads for the machine, with each argument a string of its
// own, loaded afresh each time.
func TestLaunchdService(t *testing.T) {
	has := func(paths ...string) func(string) bool {
		return func(p string) bool {
			for _, x := range paths {
				if x == p {
					return true
				}
			}
			return false
		}
	}
	kind, err := services.ManagerHere("darwin", has())
	if err != nil || kind != "launchd" {
		t.Fatalf("a Mac's way of keeping services: %q %v", kind, err)
	}
	m := services.Managers[kind]
	if m.File("agent") != "/Library/LaunchDaemons/com.patchbreech.agent.plist" || m.Mode != 0o644 {
		t.Errorf("the property list goes to %s with mode %o", m.File("agent"), m.Mode)
	}
	text := m.Text("agent", "/usr/local/bin/patchbreech", []string{"--portal", "https://portal.example", "--state", "/Library/Application Support/patchbreech/agent.json", "--tag", "a<b&c"})
	for _, want := range []string{
		"<key>Label</key>\n\t<string>com.patchbreech.agent</string>",
		"\t\t<string>/usr/local/bin/patchbreech</string>\n\t\t<string>agent</string>\n\t\t<string>--portal</string>\n\t\t<string>https://portal.example</string>",
		"<string>/Library/Application Support/patchbreech/agent.json</string>",
		"<string>a&lt;b&amp;c</string>",
		"<key>RunAtLoad</key>\n\t<true/>", "<key>KeepAlive</key>\n\t<true/>",
		"<string>/var/log/patchbreech-agent.log</string>",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the property list lacks %q:\n%s", want, text)
		}
	}
	start := m.Start("agent")
	if len(start) != 2 || !strings.Contains(strings.Join(start[0], " "), "launchctl bootout system/com.patchbreech.agent") || strings.Join(start[1], " ") != "launchctl bootstrap system /Library/LaunchDaemons/com.patchbreech.agent.plist" {
		t.Errorf("the service is started with %q", start)
	}
	if stop := m.Stop("agent"); len(stop) != 1 || strings.Join(stop[0], " ") != "launchctl bootout system/com.patchbreech.agent" {
		t.Errorf("the service is stopped with %q", stop)
	}
	// The script a portal serves takes a Mac, and sums the download with
	// the tool a Mac has.
	script := installScript("https://portal.example")
	for _, want := range []string{"linux | freebsd | darwin |", `shasum -a 256 "$dir/patchbreech"`} {
		if !strings.Contains(script, want) {
			t.Errorf("the install script lacks %q", want)
		}
	}
}
