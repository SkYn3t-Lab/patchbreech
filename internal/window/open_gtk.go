// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build linux || freebsd

package window

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// GTK and WebKitGTK are C libraries, and this program is built without a C
// compiler, so the system's own Python opens the window. See window_linux.py.
// A Linux desktop ships the bindings. On FreeBSD they are the packages of the
// ports devel/py-pygobject (py311-pygobject for Python 3.11) and
// www/webkit2-gtk (webkit2-gtk_41).
//
//go:embed window_linux.py
var script string

// pythonOf is where a system keeps its Python: FreeBSD has all that comes
// from packages under /usr/local.
func pythonOf(goos string) string {
	if goos == "freebsd" {
		return "/usr/local/bin/python3"
	}
	return "/usr/bin/python3"
}

var python = pythonOf(runtime.GOOS)

// Minimize puts a window of this program away, if it is open: GTK's own way
// to have an application do something it offers.
func Minimize(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exec.CommandContext(ctx, "gdbus", "call", "--session", "--dest", "io.github.skyn3t_lab.patchbreech."+name,
		"--object-path", "/io/github/skyn3t_lab/patchbreech/"+name, "--method", "org.gtk.Actions.Activate", "minimize", "[]", "{}").Run()
}

var errNoWindow = errors.New("this desktop has no GTK 3 with WebKitGTK for Python, which a window of patchbreech's own needs")

// Open shows the page in a window until it is closed.
func Open(o Options) error {
	if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("DISPLAY") == "" {
		return errors.New("nobody is signed in at a desktop here")
	}
	if _, err := os.Stat(python); err != nil {
		return errNoWindow
	}
	told, err := json.Marshal(map[string]any{
		"name": o.Name, "title": o.Title, "address": o.Address, "folder": o.Folder, "icon": fox,
		"width": o.Width, "height": o.Height, "corner": o.Corner, "grown": o.Grown,
	})
	if err != nil {
		return err
	}
	c := exec.Command(python, "-I", "-c", script)
	c.Stdin, c.Stderr = bytes.NewReader(told), os.Stderr
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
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
	if err == nil || errors.As(err, &ended) && ended.ExitCode() == 3 {
		return errNoWindow
	}
	return err
}
