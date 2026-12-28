// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

// AppKit and WebKit are reached by the system's own osascript, whose bridge to
// Objective-C is part of JavaScript for Automation (Apple, "JavaScript for
// Automation Release Notes", OS X 10.10): this program is built without a C
// compiler. See window_darwin.js.
//
//go:embed window_darwin.js
var script string

const osascript = "/usr/bin/osascript"

// socketOf is where the window or icon of a name listens.
func socketOf(name string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "patchbreech", name+".sock"), nil
}

// Minimize puts a window of this program away, if it is open.
func Minimize(name string) {
	if at, err := socketOf("window-" + name); err == nil {
		tellRunning(at, "minimize")
	}
}

var errNoWindow = errors.New("macOS could not show a window of patchbreech's own (it needs somebody signed in at the screen)")

// Open shows the page in a window until it is closed. Where a window of this
// name is open already it is brought to the front, and Open returns at once.
func Open(o Options) error {
	at, err := socketOf("window-" + o.Name)
	if err != nil {
		return err
	}
	if tellRunning(at, "show") == nil {
		return nil
	}
	told, err := json.Marshal(map[string]any{
		"title": o.Title, "address": o.Address, "icon": fox,
		"width": o.Width, "height": o.Height, "corner": o.Corner, "grown": o.Grown,
	})
	if err != nil {
		return err
	}
	// The address goes over standard input: it holds a code that lets in once,
	// and a command line can be read by everybody.
	c := exec.Command(osascript, "-l", "JavaScript", "-e", script)
	c.Stderr = os.Stderr
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	var one sync.Mutex
	say := func(line string) {
		one.Lock()
		defer one.Unlock()
		io.WriteString(in, line+"\n")
	}
	say(string(told))
	if l, err := listenAt(at, func(word string) { say(word) }); err == nil {
		defer l.Close()
	}
	opened := false
	for lines := bufio.NewScanner(out); lines.Scan(); {
		switch word := lines.Text(); {
		case word == "open":
			opened = true
		case o.Said != nil:
			o.Said(word)
		}
	}
	err = c.Wait()
	if opened {
		return nil // however it was closed
	}
	var ended *exec.ExitError
	if err == nil || errors.As(err, &ended) {
		return errNoWindow
	}
	return err
}
