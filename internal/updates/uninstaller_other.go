// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"context"
	"errors"
)

// ErrCanceled is an uninstall that was called off, which only Windows has: a
// package manager is not stopped halfway.
var ErrCanceled = errors.New("You canceled it. The program is still installed.")

// removeHere is for Windows, whose programs bring uninstallers of their own.
func removeHere(ctx context.Context, r Removal, quietly func(context.Context, Removal) (string, error)) (string, error) {
	return quietly(ctx, r)
}

// RunUninstaller is for Windows alone.
func RunUninstaller(file, words string) int { return 1 }
