// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The two plans are what microdnf printed in the minimal images of Rocky
// Linux 9.3 and 8.9.
func TestWhatMicrodnfWouldDo(t *testing.T) {
	for _, c := range []struct {
		file string
		n    int
		want model.Update
	}{
		{"microdnf-rocky9.txt", 84, model.Update{Provider: "dnf", Name: "xz-libs.x86_64", Current: "5.2.5-8.el9_0", Target: "5.2.5-8.el9_8.1"}},
		{"microdnf-rocky8.txt", 58, model.Update{Provider: "dnf", Name: "tzdata.noarch", Current: "2023c-2.el8", Target: "2026f-1.el8_10"}},
	} {
		b, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		found, err := parseMicrodnf(string(b))
		if err != nil || len(found) != c.n {
			t.Fatalf("%s: %d, %v", c.file, len(found), err)
		}
		there := false
		for _, u := range found {
			if u.Current == "" || u.Current == u.Target {
				t.Errorf("%s: %+v", c.file, u)
			}
			there = there || u.Name == c.want.Name && u.Current == c.want.Current && u.Target == c.want.Target
		}
		if !there {
			t.Errorf("%s has no %+v", c.file, c.want)
		}
		// With a line gone the count no longer agrees.
		if _, err := parseMicrodnf(strings.Replace(string(b), "\n "+strings.TrimSuffix(c.want.Name, ".x86_64")[:4], "\nx", 1)); err == nil {
			t.Errorf("%s: a plan that was read in part is taken for the whole", c.file)
		}
	}
	if found, err := parseMicrodnf("Downloading metadata...\nNothing to do.\n"); len(found) != 0 || err != nil {
		t.Errorf("nothing to do: %v, %v", found, err)
	}
	if _, err := parseMicrodnf("Downloading metadata...\n"); err == nil {
		t.Error("no plan is taken for nothing to do")
	}
	for nevra, want := range map[string]string{"dbus-1:1.12.8-29.el8_10.x86_64": "1:1.12.8-29.el8_10", "acl-0:2.4.0-1.el8.x86_64": "2.4.0-1.el8", "odd": ""} {
		if got := versionOf(nevra); got != want {
			t.Errorf("versionOf(%q) = %q, want %q", nevra, got, want)
		}
	}
}
