// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

//go:build !windows

package window

import (
	"errors"
	"os/exec"
	"time"
)

// Open is not there yet for this system: the page is shown in a browser.
func Open(Options) error { return errNoWindow }

var errNoWindow = errors.New("this system has no window of patchbreech's own yet")

// Identify and Shortcut are for Windows.
func Identify() {}

// Shortcut writes none on this system.
func Shortcut(file, program, arguments, words string) error { return nil }

// OpenedBy and OpenedByNothing are for Windows' notifications.
func OpenedBy(program, arguments string) error { return nil }

// OpenedByNothing has nothing to take away on this system.
func OpenedByNothing() error { return nil }

// Icons says whether this system has an icon beside the clock.
const Icons = false

// ShowIcon is not there yet for this system.
func ShowIcon(Tray) error { return errors.New("this system has no icon of patchbreech's yet") }

// Say has no box here: the words were printed already.
func Say(string, string) {}

// Minimize has nothing to put away here.
func Minimize(string) {}

// Moments says whether this system tells what the functions below ask.
const Moments = false

// FullScreen is not asked of this system yet, and neither are the others.
func FullScreen() bool { return false }

// Microphone says no.
func Microphone() bool { return false }

// Battery says no.
func Battery() bool { return false }

// Metered says no.
func Metered() bool { return false }

// Awake keeps nothing awake.
func Awake() func() { return func() {} }

// WakeAt wakes nothing.
func WakeAt(time.Time) {}

// Quiet has nothing to do here: a program has no window for its text.
func Quiet(*exec.Cmd) {}
