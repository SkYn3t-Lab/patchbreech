// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import (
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
	} {
		if got, err := ManagerHere(c.goos, only(c.path)); got != c.want {
			t.Errorf("%s with %q: %q, %v", c.goos, c.path, got, err)
		}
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
