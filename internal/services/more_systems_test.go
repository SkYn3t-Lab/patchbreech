// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import (
	"encoding/xml"
	"os/exec"
	"strings"
	"testing"
)

func TestMoreServiceManagers(t *testing.T) {
	only := func(path string) func(string) bool { return func(p string) bool { return p == path } }
	for _, c := range []struct{ goos, path, want string }{
		{"openbsd", "", "rc.d-openbsd"},
		{"netbsd", "", "rc.d-netbsd"},
		{"dragonfly", "", "rc.d-dragonfly"},
		{"linux", "/etc/runit/runsvdir", "runit"},
		{"linux", "/etc/slackware-version", "rc.local"},
		{"illumos", "", "smf"},
		{"solaris", "", "smf"},
	} {
		if got, err := ManagerHere(c.goos, only(c.path)); got != c.want {
			t.Errorf("%s with %q: %q, %v", c.goos, c.path, got, err)
		}
	}
	// Where the service is the configuration's or the maker's to add, none is.
	for _, path := range []string{"/etc/NIXOS", "/run/current-system/configuration.scm", "/usr/local/opnsense", "/usr/bin/midclt"} {
		if got, err := ManagerHere("linux", only(path)); err == nil {
			t.Errorf("%s: %q", path, got)
		}
	}
	m := smfManifest("agent", "/usr/local/bin/patchbreech", []string{"--tag", `a b<c"&100%`})
	if err := xml.Unmarshal([]byte(m), new(struct{})); err != nil || !strings.Contains(m, "100%%") {
		t.Errorf("the SMF manifest: %v\n%s", err, m)
	}
	// Each script is read by a shell, with an argument that would be taken
	// apart if it were not quoted.
	for _, name := range []string{"rc.d-openbsd", "rc.d-netbsd", "rc.d-dragonfly", "runit", "rc.local"} {
		text := Managers[name].Text("agent", "/usr/local/bin/patchbreech", []string{"--tag", "a b'c $(id)"})
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(text)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s\n%s", name, err, out, text)
		}
	}
}
