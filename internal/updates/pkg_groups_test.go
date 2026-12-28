// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"reflect"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// pkg prints two headings that end in "to be UPGRADED". Under "New groups
// to be UPGRADED" are the names of groups of packages, as pkg's own code
// prints them: a name, and the repository when there is more than one. A
// group is not an update of an installed package, and nothing under that
// heading is read as one, whatever its shape.
func TestPkgGroupsAreNotUpdates(t *testing.T) {
	out := "The following 3 package(s) will be affected (of 0 checked):\n\n" +
		"New groups to be UPGRADED:\n" +
		"\tminimal [FreeBSD-base]\n" +
		"\tdevel: 15.0 -> 15.0p14 [FreeBSD-base]\n\n" +
		"Installed packages to be UPGRADED:\n" +
		"\tcurl: 8.14.1 -> 8.16.0 [FreeBSD-ports]\n\n" +
		"New groups to be INSTALLED:\n" +
		"\t@lib32 [FreeBSD-base]\n\n" +
		"Number of packages to be upgraded: 1\n"
	want := []model.Update{{Provider: "pkg", Name: "curl", Current: "8.14.1", Target: "8.16.0"}}
	if got := parsePkg(out); !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v, want %+v", got, want)
	}
}
