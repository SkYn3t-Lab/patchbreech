// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

// Chocolatey is a tool of Windows; elsewhere there is nothing to ask.
func ownedByAdministrators(...string) error { return errNotWindows }
