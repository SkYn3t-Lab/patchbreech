// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package window

import (
	"os/exec"
	"time"
)

// Identify is for Windows.
func Identify() {}

// OpenedBy and OpenedByNothing are for Windows' notifications.
func OpenedBy(program, arguments string) error { return nil }

// OpenedByNothing has nothing to take away on this system.
func OpenedByNothing() error { return nil }

// Say has no box here: the words were printed already.
func Say(string, string) {}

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
