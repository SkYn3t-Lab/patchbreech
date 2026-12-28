// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// The changelog's first entry is for the version this program says it is,
// and says something; every entry has a version, a day and at least one
// line; and no version is there twice. A release takes its notes from the
// entry, so a version cannot be released with none.
func TestTheChangelogHasThisVersion(t *testing.T) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile(`(?m)^## (\S+) - (\d{4}-\d{2}-\d{2})$`)
	found := heading.FindAllStringSubmatchIndex(string(b), -1)
	if len(found) == 0 {
		t.Fatal("the changelog has no entry")
	}
	seen := map[string]bool{}
	for i, at := range found {
		v := string(b[at[2]:at[3]])
		end := len(b)
		if i+1 < len(found) {
			end = found[i+1][0]
		}
		if !strings.Contains(string(b[at[1]:end]), "\n- ") {
			t.Errorf("the entry for %s says nothing", v)
		}
		if seen[v] {
			t.Errorf("%s is in the changelog twice", v)
		}
		seen[v] = true
		if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
			t.Errorf("%q is not a version", v)
		}
	}
	if first := string(b[found[0][2]:found[0][3]]); first != version.Version {
		t.Errorf("the changelog's first entry is for %s, and this program is %s: write what %s changed", first, version.Version, version.Version)
	}
	if n := strings.Count(string(b), "\n## "); n != len(found) {
		t.Errorf("%d headings of the changelog are not a version and a day", n-len(found))
	}
}
