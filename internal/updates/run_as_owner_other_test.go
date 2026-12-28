// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"slices"
	"testing"
)

func TestGroupsAProgramMayHave(t *testing.T) {
	var many []uint32
	for g := uint32(720); g > 700; g-- {
		many = append(many, g)
	}
	many = append(many, 20, 80)
	got := groupsTaken("darwin", 710, many)
	if len(got) != 16 || got[0] != 710 || !slices.Contains(got, 20) || !slices.Contains(got, 80) || slices.Contains(got, 720) {
		t.Errorf("a Mac's account in 22 groups gets %v", got)
	}
	if n := slices.Index(got[1:], 710); n != -1 {
		t.Errorf("the account's own group is there twice: %v", got)
	}
	if got := groupsTaken("linux", 710, many); len(got) != 22 {
		t.Errorf("Linux takes them all, and got %d", len(got))
	}
	if got := groupsTaken("darwin", 20, []uint32{20, 80}); len(got) != 2 {
		t.Errorf("a short list stays as it is, and is %v", got)
	}
}
