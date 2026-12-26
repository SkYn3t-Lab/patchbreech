// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

//go:build !windows

package window

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheEntryOfTheApplicationsMenu(t *testing.T) {
	share := filepath.Join(t.TempDir(), "share")
	file := filepath.Join(share, "applications", "patchbreech.desktop")
	if err := Shortcut(file, "/usr/local/bin/patchbreech", `home open --state "/srv/100% mine"`, "Updates of this computer"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"[Desktop Entry]\n", "\nName=patchbreech\n", "\nIcon=patchbreech\n", "\nStartupWMClass=patchbreech\n",
		"\nExec=\"/usr/local/bin/patchbreech\" home open --state \"/srv/100%% mine\"\n"} {
		if !strings.Contains(string(got), line) {
			t.Errorf("%q is not in\n%s", line, got)
		}
	}
	icon := filepath.Join(share, "icons", "hicolor", "256x256", "apps", "patchbreech.png")
	if b, err := os.ReadFile(icon); err != nil || !strings.HasPrefix(string(b), "\x89PNG") {
		t.Errorf("the icon: %v", err)
	}
	if err := NoShortcut(file); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{file, icon} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s is still there", gone)
		}
	}
	if err := NoShortcut(file); err != nil {
		t.Errorf("taken away twice: %v", err)
	}
	if err := Shortcut("", "x", "", ""); err != nil {
		t.Errorf("a system without such a menu: %v", err)
	}
}
