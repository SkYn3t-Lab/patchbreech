// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// atSignIn is where launchd looks for what it starts in every account's
// session (Apple, "Creating Launch Daemons and Agents").
const atSignIn = "/Library/LaunchAgents/" + iconLabel + ".plist"

// Shortcut writes the application at file, /Applications/patchbreech.app.
func Shortcut(file, program, arguments, _ string) error {
	if file == "" {
		return nil
	}
	return writeApp(file, program, arguments)
}

// NoShortcut takes away what Shortcut wrote.
func NoShortcut(file string) error {
	if file == "" {
		return nil
	}
	return removeApp(file)
}

// AtSignIn has the icon started at each sign-in, and now for the person at the
// screen.
func AtSignIn(program, arguments string) error {
	text, err := iconAgent(program, arguments)
	if err != nil {
		return err
	}
	if err := os.WriteFile(atSignIn, []byte(text), 0o644); err != nil {
		return err
	}
	// It fails where the icon runs already, which then notices the new
	// program by itself.
	atScreen("bootstrap", atSignIn)
	return nil
}

// NotAtSignIn takes it away.
func NotAtSignIn() error {
	atScreen("bootout", atSignIn)
	if err := os.Remove(atSignIn); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// atScreen tells launchd about the list in the session of the person at the
// screen, who owns /dev/console; root's owns it where nobody is signed in.
func atScreen(verb, list string) {
	info, err := os.Stat("/dev/console")
	if err != nil {
		return
	}
	who, ok := info.Sys().(*syscall.Stat_t)
	if !ok || who.Uid == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	exec.CommandContext(ctx, "/bin/launchctl", verb, "gui/"+strconv.Itoa(int(who.Uid)), list).Run()
}
