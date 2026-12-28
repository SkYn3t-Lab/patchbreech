// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows && !linux && !freebsd && !darwin

package window

import "errors"

// Open is not there yet for this system: the page is shown in a browser.
func Open(Options) error { return errors.New("this system has no window of patchbreech's own yet") }

// Minimize has nothing to put away here.
func Minimize(string) {}
