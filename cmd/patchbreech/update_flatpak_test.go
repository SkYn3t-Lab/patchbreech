// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"strings"
	"testing"
)

// flatpakMachine answers as flatpak does when asked for everything, and
// notes what it was asked.
type flatpakMachine struct{ ran []string }

func (m *flatpakMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	m.ran = append(m.ran, line)
	switch {
	case strings.HasPrefix(line, "flatpak remote-ls"):
		return "org.freedesktop.Platform.ffmpeg-full\t\tb9c44178a07e\norg.gnome.Calculator\t47.1\t0123456789ab\n", nil
	case strings.HasPrefix(line, "flatpak list"):
		return "org.freedesktop.Platform.ffmpeg-full\t\tbd53ea8d6230\norg.gnome.Calculator\t47.0\tfedcba987654\n", nil
	}
	return "", nil
}

// A scan asks flatpak for everything that is installed, the extensions of
// a runtime among it: flatpak updates those too, and leaves them out of
// its lists unless asked for all. A flatpak with no version is known by
// its build.
func TestFlatpakScansEverythingInstalled(t *testing.T) {
	m := &flatpakMachine{}
	found, err := (flatpakProvider{m}).Scan(context.Background())
	if err != nil || len(found) != 2 {
		t.Fatalf("%d updates, %v: %+v", len(found), err, found)
	}
	for _, line := range m.ran {
		if !strings.Contains(line, " --all ") {
			t.Errorf("flatpak was not asked for everything: %s", line)
		}
	}
	if u := found[0]; u.Name != "org.freedesktop.Platform.ffmpeg-full" || u.Current != "bd53ea8d6230" || u.Target != "b9c44178a07e" {
		t.Errorf("an extension of a runtime: %+v", u)
	}
	if u := found[1]; u.Name != "org.gnome.Calculator" || u.Current != "47.0" || u.Target != "47.1" {
		t.Errorf("an application: %+v", u)
	}
}
