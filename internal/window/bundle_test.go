// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package window

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheApplicationOfAMac(t *testing.T) {
	app := filepath.Join(t.TempDir(), "patchbreech.app")
	if err := writeApp(app, "/usr/local/bin/patchbreech", `home open --state "/Users/Shared/our data" --port 9000`); err != nil {
		t.Fatal(err)
	}
	read := func(at string) string {
		b, err := os.ReadFile(filepath.Join(app, at))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got, want := read("Contents/MacOS/patchbreech"), "#!/bin/sh\n\"/usr/local/bin/patchbreech\" home open --state \"/Users/Shared/our data\" --port 9000 >/dev/null 2>&1 &\n"; got != want {
		t.Errorf("it runs\n%s", got)
	}
	if at, err := os.Stat(filepath.Join(app, "Contents/MacOS/patchbreech")); err != nil || at.Mode().Perm()&0o111 == 0 {
		t.Errorf("it cannot be run: %v", err)
	}
	for _, want := range []string{"<string>com.patchbreech.app</string>", "<key>CFBundleExecutable</key>\n\t<string>patchbreech</string>", "<string>APPL</string>", "LSUIElement"} {
		if !strings.Contains(read("Contents/Info.plist"), want) {
			t.Errorf("%q is not in the Info.plist", want)
		}
	}
	icon := []byte(read("Contents/Resources/patchbreech.icns"))
	if string(icon[:4]) != "icns" || int(binary.BigEndian.Uint32(icon[4:])) != len(icon) || string(icon[8:12]) != "ic08" ||
		int(binary.BigEndian.Uint32(icon[12:])) != len(icon)-8 || string(icon[17:20]) != "PNG" {
		t.Errorf("the icon is not one: % x", icon[:20])
	}
	if err := removeApp(app); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(app); err == nil {
		t.Error("it is still there")
	}
	if err := removeApp(app); err != nil {
		t.Errorf("taken away twice: %v", err)
	}
	os.MkdirAll(filepath.Join(app, "Contents"), 0o755)
	os.WriteFile(filepath.Join(app, "Contents/Info.plist"), []byte("<string>com.example.other</string>"), 0o644)
	if removeApp(app) == nil {
		t.Error("somebody else's application was taken away")
	}
}

func TestTheAgentThatStartsTheIcon(t *testing.T) {
	got, err := iconAgent("/usr/local/bin/patchbreech", `home icon --state "/a & b"`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<string>com.patchbreech.icon</string>",
		`<string>exec &#34;/usr/local/bin/patchbreech&#34; home icon --state &#34;/a &amp; b&#34;</string>`, "<key>SuccessfulExit</key>\n\t\t<false/>", "Aqua"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in\n%s", want, got)
		}
	}
	for _, bad := range []string{`home icon --state "$(reboot)"`, "home icon --state \"`id`\""} {
		if _, err := iconAgent("/usr/local/bin/patchbreech", bad); err == nil {
			t.Errorf("%q was put in a command", bad)
		}
	}
}
