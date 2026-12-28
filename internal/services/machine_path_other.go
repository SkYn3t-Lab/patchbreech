// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package services

// OnPath has nothing to do where programs are put into a folder that every
// account's PATH has already.
func OnPath(string) (bool, error) { return false, nil }

// OffPath has nothing to take back there.
func OffPath(string, string) error { return nil }
