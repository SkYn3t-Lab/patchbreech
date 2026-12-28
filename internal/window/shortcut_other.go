// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package window

import (
	_ "embed"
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

// foxFile is the icon of the entry at file, .../share/applications/x.desktop,
// where a desktop looks for one of its size.
func foxFile(file string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(file)), "icons", "hicolor", "256x256", "apps", strings.TrimSuffix(filepath.Base(file), ".desktop")+".png")
}

// noticed gives the icon theme's own folder a new date, which is what a
// running desktop goes by to look for icons again (the Icon Theme
// Specification): without it an icon that is new or replaced stays a generic
// picture until the next sign-in.
func noticed(file string) {
	theme := filepath.Dir(filepath.Dir(filepath.Dir(foxFile(file))))
	now := time.Now()
	_ = os.Chtimes(theme, now, now)
}

// entry is what the applications menu of a desktop reads (the Desktop Entry
// Specification of freedesktop.org). The file's name is the one the window
// goes by, which is how a desktop knows the two belong together.
func entry(name, program, arguments, words string) string {
	command := strings.NewReplacer("%", "%%", `\`, `\\`).Replace(`"` + program + `" ` + arguments)
	return "[Desktop Entry]\nType=Application\nName=" + name + "\nComment=" + words +
		"\nExec=" + command + "\nIcon=" + name + "\nTerminal=false\nCategories=System;Settings;\nKeywords=update;upgrade;security;uninstall;\nStartupWMClass=" + name + "\n"
}

// atSignIn has every desktop start the fox beside the clock when somebody
// signs in (the Desktop Application Autostart Specification). It ends at once
// for an account that patchbreech is not for.
const atSignIn = "/etc/xdg/autostart/patchbreech.desktop"

// AtSignIn writes it.
func AtSignIn(program, arguments string) error {
	if !Icons {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(atSignIn), 0o755); err != nil {
		return err
	}
	return os.WriteFile(atSignIn, []byte(entry("patchbreech", program, arguments, "Shows beside the clock whether this computer has updates")+"NoDisplay=true\nX-GNOME-Autostart-Delay=5\n"), 0o644)
}

// NotAtSignIn takes it away.
func NotAtSignIn() error {
	if err := os.Remove(atSignIn); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Shortcut writes the entry of the applications menu at file, and its icon.
// Without a file, this system has no such menu.
func Shortcut(file, program, arguments, words string) error {
	if file == "" {
		return nil
	}
	name := strings.TrimSuffix(filepath.Base(file), ".desktop")
	for at, what := range map[string][]byte{foxFile(file): fox, file: []byte(entry(name, program, arguments, words))} {
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(at, what, 0o644); err != nil {
			return err
		}
	}
	noticed(file)
	return nil
}

// NoShortcut takes away what Shortcut wrote.
func NoShortcut(file string) error {
	if file == "" {
		return nil
	}
	var all error
	for _, at := range []string{file, foxFile(file)} {
		if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
			all = errors.Join(all, err)
		}
	}
	noticed(file)
	return all
}
