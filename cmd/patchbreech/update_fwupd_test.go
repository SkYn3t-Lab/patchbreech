// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestFirmwareIsInstalledOnlyWhenItIsNamed(t *testing.T) {
	pending := []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2"}, {Provider: model.FwupdKind, Name: "System Firmware", Current: "1.0", Target: "1.1", Security: true}}
	for name, c := range map[string]struct {
		s    model.Selection
		want int
	}{
		"everything":     {model.Selection{Mode: "all"}, 1},
		"security":       {model.Selection{Mode: "security"}, 0},
		"the kind":       {model.Selection{Mode: "all", Providers: []string{model.FwupdKind}}, 1},
		"both kinds":     {model.Selection{Mode: "all", Providers: []string{"apt", model.FwupdKind}}, 2},
		"a pattern":      {model.Selection{Mode: "match", Match: "*"}, 1},
		"the one update": {model.Selection{Mode: "manual", Items: []model.Item{{Provider: model.FwupdKind, Name: "System Firmware"}}}, 1},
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
