// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// An address is told from one with a password in it, which is the one
// that may not be typed into a command.
func TestAnAddressIsKnownToHoldAPassword(t *testing.T) {
	for address, want := range map[string]bool{
		"postgres://user:s3cret@host:5432/name":     true,
		"postgres://user:@host/name":                true,
		"postgres://user@host/name?password=s3cret": true,
		"host=h user=u password=s3cret":             true,
		"postgres://user:s3cret@host/%zz":           true, // cannot be read
		"postgres://user@host:5432/name":            false,
		"postgres://host/name?sslmode=verify-full":  false,
		"postgres:///name?host=/var/run/postgresql": false,
		"": false,
	} {
		if got := hostos.HoldsPassword(address); got != want {
			t.Errorf("%q: holds a password: %v, want %v", address, got, want)
		}
	}
}

// What is said of a typed secret names both flags and never the secret.
func TestWhatIsSaidOfATypedSecret(t *testing.T) {
	said := hostos.TypedSecret("the enrollment token", "--enroll", "--enroll-file").Error()
	for _, want := range []string{"the enrollment token was typed into the command with --enroll,", "Nothing was done with it", "name the file with --enroll-file"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not in %q", want, said)
		}
	}
}
