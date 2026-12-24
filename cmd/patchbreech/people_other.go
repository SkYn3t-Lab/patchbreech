// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import (
	"context"
	"errors"
)

// Acting as a person of the machine is built for Windows only
// (people_windows.go). Elsewhere nobody is listed and nothing is run.

var errNotWindows = errors.New("acting as a person of the machine is built for Windows only")

func everybody() ([]person, error) { return nil, nil }

func runsAsSystem() bool { return false }

type asPerson struct{ who person }

func (asPerson) Run(context.Context, string, ...string) (string, error) {
	return "", errNotWindows
}

func (asPerson) folderOf(string) (string, error) { return "", errNotWindows }
