// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What softwareupdate lists is read into updates: the label it installs
// by, the version, and whether installing it restarts the machine.
func TestSoftwareUpdateList(t *testing.T) {
	out := `Software Update Tool

Finding available software
Software Update found the following new or updated software:
* Label: macOS Sequoia 15.6.1-24G90
	Title: macOS Sequoia 15.6.1, Version: 15.6.1, Size: 3421560KiB, Recommended: YES, Action: restart,
* Label: Safari18.6MontereyAuto-18.6
	Title: Safari, Version: 18.6, Size: 163420KiB, Recommended: YES,
* Label: Command Line Tools for Xcode-16.4
	Title: Command Line Tools for Xcode, Version: 16.4, Size: 801233KiB, Recommended: YES,
`
	got := parseSoftwareUpdate(out)
	if len(got) != 3 {
		t.Fatalf("%d updates were read: %+v", len(got), got)
	}
	want := []model.Update{
		{Provider: "softwareupdate", Name: "Command Line Tools for Xcode-16.4", Target: "16.4"},
		{Provider: "softwareupdate", Name: "Safari18.6MontereyAuto-18.6", Target: "18.6"},
		{Provider: "softwareupdate", Name: "macOS Sequoia 15.6.1-24G90", Target: "15.6.1", Restart: "always"},
	}
	for i := range want {
		if got[i].Provider != want[i].Provider || got[i].Name != want[i].Name || got[i].Target != want[i].Target || got[i].Restart != want[i].Restart {
			t.Errorf("update %d is %+v, want %+v", i, got[i], want[i])
		}
	}
	for _, none := range []string{"Software Update Tool\n\nFinding available software\nNo new software available.\n", "", "Title: with no label before it, Version: 1,"} {
		if got := parseSoftwareUpdate(none); len(got) != 0 {
			t.Errorf("%q was read as %+v", none, got)
		}
	}
}

// What Homebrew says is outdated is read into updates: a formula by its
// name, a cask marked as one, a pinned formula reported and held back.
func TestBrewOutdated(t *testing.T) {
	out := `Warning: something Homebrew says first
{
  "formulae": [
    {"name": "openssl@3", "installed_versions": ["3.4.0", "3.4.1"], "current_version": "3.5.0", "pinned": false, "pinned_version": null},
    {"name": "node", "installed_versions": ["22.1.0"], "current_version": "24.0.0", "pinned": true, "pinned_version": "22.1.0"}
  ],
  "casks": [
    {"name": "firefox", "installed_versions": ["130.0"], "current_version": "131.0"},
    {"name": "older-shape", "installed_versions": "1.0", "current_version": "2.0"}
  ]
}`
	got, err := parseBrewOutdated(out)
	if err != nil || len(got) != 4 {
		t.Fatalf("%d updates, %v: %+v", len(got), err, got)
	}
	by := map[string]model.Update{}
	for _, u := range got {
		by[u.Name] = u
	}
	if u := by["openssl@3"]; u.Current != "3.4.1" || u.Target != "3.5.0" || u.Blocked != "" || u.Provider != "brew" {
		t.Errorf("a formula: %+v", u)
	}
	if u := by["node"]; !strings.Contains(u.Blocked, "brew unpin node") {
		t.Errorf("a pinned formula is not held back: %+v", u)
	}
	if u := by["cask/firefox"]; u.Current != "130.0" || u.Target != "131.0" {
		t.Errorf("a cask: %+v", u)
	}
	if u := by["cask/older-shape"]; u.Current != "1.0" {
		t.Errorf("a cask whose installed version is one string: %+v", u)
	}
	if got, err := parseBrewOutdated(`{"formulae":[],"casks":[]}`); err != nil || len(got) != 0 {
		t.Errorf("nothing outdated: %v %+v", err, got)
	}
	if _, err := parseBrewOutdated("Error: not JSON at all {"); err == nil {
		t.Error("what is not JSON was read without complaint")
	}
}

// macMachine notes what it was asked to run.
type macMachine struct {
	ran  []string
	fail bool
}

func (m *macMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	// A script handed to sh is left out of the note: what follows it is
	// what was asked of Homebrew.
	if name == "sh" && len(args) > 2 {
		args = args[2:]
	}
	m.ran = append(m.ran, name+" "+strings.Join(args, " "))
	if m.fail {
		return "", errors.New("exit status 1")
	}
	return "", nil
}

// Installing asks each tool for exactly what was chosen: softwareupdate by
// label and without restarting, Homebrew for the formulae and then for the
// casks, each named as what it is.
func TestMacInstalls(t *testing.T) {
	ctx := context.Background()
	m := &macMachine{}
	if err := (softwareUpdateProvider{m}).Apply(ctx, []model.Update{{Name: "macOS Sequoia 15.6.1-24G90"}, {Name: "Safari18.6MontereyAuto-18.6"}}); err != nil {
		t.Fatal(err)
	}
	if len(m.ran) != 1 || m.ran[0] != "softwareupdate --install macOS Sequoia 15.6.1-24G90 Safari18.6MontereyAuto-18.6" || strings.Contains(m.ran[0], "--restart") {
		t.Errorf("softwareupdate was run as %q", m.ran)
	}
	m = &macMachine{}
	if err := (brewProvider{m}).Apply(ctx, []model.Update{{Name: "cask/firefox"}, {Name: "openssl@3"}, {Name: "jq"}}); err != nil {
		t.Fatal(err)
	}
	if len(m.ran) != 2 || m.ran[0] != "sh brew upgrade --formula openssl@3 jq" || m.ran[1] != "sh brew upgrade --cask firefox" {
		t.Errorf("Homebrew was run as %q", m.ran)
	}
	m = &macMachine{fail: true}
	if err := (brewProvider{m}).Apply(ctx, []model.Update{{Name: "jq"}, {Name: "cask/firefox"}}); err == nil || len(m.ran) != 1 {
		t.Errorf("a failed upgrade of formulae went on to the casks: %v %q", err, m.ran)
	}
	// Homebrew is never run as root: the script that runs it says so.
	for _, want := range []string{`sudo -H -u "$owner"`, "/opt/homebrew/bin/brew", "/usr/local/bin/brew", `[ "$owner" != root ]`} {
		if !strings.Contains(brewRun, want) {
			t.Errorf("the way Homebrew is run lacks %q", want)
		}
	}
	// Both kinds are among the kinds this build knows, and named as not
	// yet proved.
	have := map[string]bool{}
	for _, p := range providers("", Options{}, "") {
		have[p.Name()] = true
	}
	for kind := range unprovedKinds {
		if !have[kind] {
			t.Errorf("%s is named as not yet proved and is no kind of update", kind)
		}
	}
	if !have["softwareupdate"] || !have["brew"] {
		t.Error("the kinds of update of macOS are not among those this build knows")
	}
}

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
	kind, err := managerHere("darwin", has())
	if err != nil || kind != "launchd" {
		t.Fatalf("a Mac's way of keeping services: %q %v", kind, err)
	}
	m := managers[kind]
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
	for _, want := range []string{"linux | freebsd | darwin)", `shasum -a 256 "$dir/patchbreech"`} {
		if !strings.Contains(script, want) {
			t.Errorf("the install script lacks %q", want)
		}
	}
}
