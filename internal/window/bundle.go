// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package window

// What macOS takes of this program: an application in /Applications and a
// LaunchAgent that starts the icon at a sign-in. It is written here, apart
// from shortcut_darwin.go, so that it is tested on any system.

import (
	_ "embed"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The fox, as tools/home-icons.py draws it.
//
//go:embed patchbreech.png
var fox []byte

const (
	bundleID  = "com.patchbreech.app"
	iconLabel = "com.patchbreech.icon"
)

// icns is an icon file of macOS holding one PNG of 256 points: the word
// "icns" and the length of the whole, then for each picture its type, "ic08"
// for that size, and its length with these eight bytes counted. Apple
// publishes no description of the format; tests/mac.sh has macOS's own sips
// read it.
func icns(picture []byte) []byte {
	out := []byte("icns")
	out = binary.BigEndian.AppendUint32(out, uint32(16+len(picture)))
	out = append(out, "ic08"...)
	out = binary.BigEndian.AppendUint32(out, uint32(8+len(picture)))
	return append(out, picture...)
}

// command is the line of /bin/sh that runs program with these words. The
// words are quoted already (services.homeWords); a character that the shell
// reads inside quotes is refused rather than run.
func command(program, arguments string) (string, error) {
	if strings.ContainsAny(program+arguments, "$`\\\n") || strings.Contains(program, `"`) {
		return "", errors.New("the folder or the program's path holds a $, a backquote or a backslash, which patchbreech does not put in a command of the shell")
	}
	return `exec "` + program + `" ` + arguments, nil
}

func escaped(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

const plistHead = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`

// infoPlist describes the application. LSUIElement: the program that is
// started only opens the window and is nothing in the Dock itself.
func infoPlist(name string) string {
	s := plistHead
	for _, kv := range [][2]string{{"CFBundleName", name}, {"CFBundleIdentifier", bundleID}, {"CFBundleExecutable", name},
		{"CFBundleIconFile", name}, {"CFBundlePackageType", "APPL"}, {"CFBundleInfoDictionaryVersion", "6.0"}} {
		s += "\t<key>" + kv[0] + "</key>\n\t<string>" + escaped(kv[1]) + "</string>\n"
	}
	return s + "\t<key>LSUIElement</key>\n\t<true/>\n</dict>\n</plist>\n"
}

// writeApp writes the application at folder, /Applications/name.app, which
// runs the program with these words. It goes on in the background, so that
// opening the application again opens again: a window that is there already
// comes to the front.
func writeApp(folder, program, arguments string) error {
	run, err := command(program, arguments)
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(filepath.Base(folder), ".app")
	for _, f := range []struct {
		at   string
		what []byte
		mode os.FileMode
	}{
		{"Contents/Info.plist", []byte(infoPlist(name)), 0o644},
		{"Contents/MacOS/" + name, []byte("#!/bin/sh\n" + strings.TrimPrefix(run, "exec ") + " >/dev/null 2>&1 &\n"), 0o755},
		{"Contents/Resources/" + name + ".icns", icns(fox), 0o644},
	} {
		at := filepath.Join(folder, f.at)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(at, f.what, f.mode); err != nil {
			return err
		}
	}
	// The Finder looks at the date of the folder to read an application anew.
	now := time.Now()
	_ = os.Chtimes(folder, now, now)
	return nil
}

// removeApp takes away what writeApp wrote, and nothing that another program
// put under the same name.
func removeApp(folder string) error {
	b, err := os.ReadFile(filepath.Join(folder, "Contents", "Info.plist"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.Contains(string(b), "<string>"+bundleID+"</string>") {
		return errors.New(folder + " is not the application patchbreech wrote, so it was left")
	}
	return os.RemoveAll(folder)
}

// iconAgent is the property list of launchd for the icon (Apple, "Creating
// Launch Daemons and Agents"): in every account's graphical session, started
// again when it ends badly, which it does when the program was replaced, and
// left alone when somebody hid it.
func iconAgent(program, arguments string) (string, error) {
	run, err := command(program, arguments)
	if err != nil {
		return "", err
	}
	return plistHead + `	<key>Label</key>
	<string>` + iconLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>/bin/sh</string>
		<string>-c</string>
		<string>` + escaped(run) + `</string>
	</array>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ThrottleInterval</key>
	<integer>10</integer>
</dict>
</plist>
`, nil
}
