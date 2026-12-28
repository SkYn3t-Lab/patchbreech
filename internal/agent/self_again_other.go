// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package agent

import (
	"os"
	"syscall"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// startedAs is what this process was started with. The program takes the
// name of its part, such as "agent", out of os.Args before it reads the
// flags, so that is not what a new one can be started with.
var startedAs = append([]string(nil), os.Args...)

// startAgain has this process become the program that is in its file now,
// with the same arguments and under the same number, so that whatever looks
// after the service notices nothing. It is replaced in tests.
var startAgain = func(bin string) {
	err := syscall.Exec(bin, startedAs, os.Environ())
	logs.Logf("error", "The new program could not be started in this one's place: "+err.Error())
	os.Exit(1) // the service starts it
}
