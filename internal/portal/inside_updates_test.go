// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestWhatBringsAContainerUpToDate(t *testing.T) {
	c := model.InsideContainer{Name: "web", Late: []model.Update{{Name: "musl"}}}
	for want, pending := range map[string][]model.Update{
		"own update brings it":    {{Provider: "container", Name: "web"}},
		"held back: pinned":       {{Provider: "container", Name: "web", Blocked: "pinned"}},
		"for whoever makes the i": {{Provider: "apt", Name: "web"}},
	} {
		if got := remedyFor(c, pending); !strings.Contains(got, want) {
			t.Errorf("%q, want it to say %q", got, want)
		}
	}
	if remedyFor(model.InsideContainer{Name: "web"}, nil) != "" {
		t.Error("nothing is out of date, and something helps")
	}
}
