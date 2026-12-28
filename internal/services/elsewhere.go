// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package services

// AsService is for Windows, whose service control manager a service has to
// answer (scm.go). Everywhere else a service is a program that
// runs, and this says so: nothing was done, and the caller runs the work.
func AsService(work func()) bool { return false }
