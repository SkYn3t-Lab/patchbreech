// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"context"
	"errors"
)

// Acting as a person of the machine is built for Windows only
// (people_windows.go). Elsewhere nobody is listed and nothing is run.

var errNotWindows = errors.New("acting as a person of the machine is built for Windows only")

func Everybody() ([]person, error) { return nil, nil }

func RunsAsSystem() bool { return false }

type AsPerson struct{ Who person }

func (AsPerson) Run(context.Context, string, ...string) (string, error) {
	return "", errNotWindows
}

func (AsPerson) folderOf(string) (string, error) { return "", errNotWindows }
