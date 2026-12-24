// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The numbers the README states are the numbers the program has. A check
// added, a kind of update added or a theme added without the README being
// told fails here, so that what is claimed is always what is there.
func TestTheREADMEsNumbersAreTheProgramsOwn(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	for _, c := range []struct {
		what    string
		pattern string
		have    int
	}{
		{"security checks on Linux", `\((\d+) checks on Linux`, len(complianceChecks)},
		{"security checks on Windows", `(\d+) on Windows, \d+ on FreeBSD\)`, len(complianceWindowsChecks)},
		{"security checks on FreeBSD", `\d+ on Windows, (\d+) on FreeBSD\)`, len(complianceBSDChecks)},
		{"color themes", `one of (ten) color themes`, len(palettes)},
		{"kinds of update", `Working today: (\d+) kinds of update`, len(providers("", Options{}, "")) - len(unprovedKinds) - len(reportOnlyKinds)},
	} {
		m := regexp.MustCompile(c.pattern).FindStringSubmatch(readme)
		if m == nil {
			t.Errorf("the README no longer says how many %s there are, in the words this test looks for (%s)", c.what, c.pattern)
			continue
		}
		said, err := strconv.Atoi(strings.Replace(m[1], "ten", "10", 1))
		if err != nil || said != c.have {
			t.Errorf("the README says there are %s %s, and the program has %d", m[1], c.what, c.have)
		}
	}
}
