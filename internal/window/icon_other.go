// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows && !linux

package window

import "errors"

// Icons says whether this system has an icon beside the clock.
const Icons = false

// ShowIcon is not there yet for this system.
func ShowIcon(Tray) error { return errors.New("this system has no icon of patchbreech's yet") }

// Minimize has nothing to put away here.
func Minimize(string) {}
