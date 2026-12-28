// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package model

import (
	"strings"
	"testing"
)

func TestFirmwareIsInstalledOnlyWhenItIsNamed(t *testing.T) {
	pending := []Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2"}, {Provider: FwupdKind, Name: "System Firmware", Current: "1.0", Target: "1.1", Security: true}}
	for name, c := range map[string]struct {
		s    Selection
		want int
	}{
		"everything":     {Selection{Mode: "all"}, 1},
		"security":       {Selection{Mode: "security"}, 0},
		"the kind":       {Selection{Mode: "all", Providers: []string{FwupdKind}}, 1},
		"both kinds":     {Selection{Mode: "all", Providers: []string{"apt", FwupdKind}}, 2},
		"a pattern":      {Selection{Mode: "match", Match: "*"}, 1},
		"the one update": {Selection{Mode: "manual", Items: []Item{{Provider: FwupdKind, Name: "System Firmware"}}}, 1},
	} {
		chosen, _, skipped := c.s.Pick(pending)
		if len(chosen) != c.want {
			t.Errorf("%s: %+v", name, chosen)
		}
		if name == "everything" && (len(skipped) != 1 || !strings.Contains(c.s.Leaves(skipped[0]), "names the kind fwupd")) {
			t.Errorf("%s: left out %+v", name, skipped)
		}
	}
}
