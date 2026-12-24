// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import (
	"os"
	"syscall"
)

// startAgain has this process become the program that is in its file now,
// with the same arguments and under the same number, so that whatever looks
// after the service notices nothing. It is replaced in tests.
var startAgain = func(bin string) {
	err := syscall.Exec(bin, os.Args, os.Environ())
	logf("error", "The new program could not be started in this one's place: "+err.Error())
	os.Exit(1) // the service starts it
}
