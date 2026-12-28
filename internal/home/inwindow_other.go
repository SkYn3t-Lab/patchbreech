// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows && !linux && !freebsd && !darwin

package home

// inWindow shows nothing on a system that has no window of this program's
// yet: the page opens in the browser there.
func inWindow(string, bool, bool, func()) (bool, error) { return false, nil }
