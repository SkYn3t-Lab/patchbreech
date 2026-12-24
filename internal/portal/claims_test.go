// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hardening"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The numbers the README and docs/PORTAL.md state are the numbers the program has. A check
// added, a kind of update added or a theme added without the README being
// told fails here, so that what is claimed is always what is there.
func TestTheREADMEsNumbersAreTheProgramsOwn(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	portal, err := os.ReadFile("../../docs/PORTAL.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b) + string(portal)
	for _, c := range []struct {
		what    string
		pattern string
		have    int
	}{
		{"security checks on Linux", `\((\d+) checks on Linux`, len(hardening.Checks)},
		{"security checks on Windows", `(\d+) on Windows, \d+ on FreeBSD\)`, len(hardening.WindowsChecks)},
		{"security checks on FreeBSD", `\d+ on Windows, (\d+) on FreeBSD\)`, len(hardening.BSDChecks)},
		{"color themes", `one of (ten) color themes`, len(palettes)},
		{"kinds of update", `Working today: (\d+) kinds of update`, len(updates.Providers("", updates.Options{}, "")) - len(updates.UnprovedKinds) - len(updates.ReportOnlyKinds)},
	} {
		m := regexp.MustCompile(c.pattern).FindStringSubmatch(readme)
		if m == nil {
			t.Errorf("the README and docs/PORTAL.md no longer say how many %s there are, in the words this test looks for (%s)", c.what, c.pattern)
			continue
		}
		said, err := strconv.Atoi(strings.Replace(m[1], "ten", "10", 1))
		if err != nil || said != c.have {
			t.Errorf("the README or docs/PORTAL.md says there are %s %s, and the program has %d", m[1], c.what, c.have)
		}
	}
}
