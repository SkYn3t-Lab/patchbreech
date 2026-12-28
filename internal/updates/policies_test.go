// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"strings"
	"testing"
)

func TestSelectionLeavesAndWire(t *testing.T) {
	curl := model.Update{Provider: "apt", Name: "curl", Current: "8.5.0-1", Target: "8.5.0-2"}
	pg := model.Update{Provider: "apt", Name: "postgresql-16", Current: "16.4", Target: "16.8"}
	kernel := model.Update{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-60", Target: "6.8.0-61"}

	s := model.Selection{Mode: "all", Exclude: []string{"Postgresql*"}, Young: []string{"apt|curl"}}
	if why := s.Leaves(pg); !strings.Contains(why, "Never installed") {
		t.Errorf("an excluded update is left because %q", why)
	}
	if why := s.Leaves(curl); !strings.Contains(why, "Not yet") {
		t.Errorf("a young update is left because %q", why)
	}
	if why := s.Leaves(kernel); why != "" {
		t.Errorf("a kernel is left by a selection that does not narrow: %q", why)
	}
	if why := (model.Selection{Mode: "all", Only: "routine"}).Leaves(kernel); !strings.Contains(why, "kernel") {
		t.Errorf("a kernel is left by a routine-only selection because %q", why)
	}
	chosen, _, skipped := s.Pick([]model.Update{curl, pg, kernel})
	if strings.Join(Names(chosen), " ") != "linux-image-generic" || strings.Join(Names(skipped), " ") != "curl postgresql-16" {
		t.Errorf("picked %v, skipped %v", Names(chosen), Names(skipped))
	}

	// Anything that narrows makes the mode one an old agent does not know.
	for _, c := range []struct {
		s    model.Selection
		mode string
	}{
		{model.Selection{Mode: "all"}, "all"},
		{model.Selection{Mode: "security", Only: "routine"}, "security+routine"},
		{model.Selection{Mode: "all", Exclude: []string{"x*"}}, "all+"},
		{model.Selection{Mode: "all", Young: []string{"apt|curl"}}, "all+"},
	} {
		w := c.s.Wire()
		if w.Mode != c.mode || w.Only != "" {
			t.Errorf("%+v goes out as mode %q only %q, want %q", c.s, w.Mode, w.Only, c.mode)
		}
		// And what goes out picks the same as what was meant.
		a, _, _ := c.s.Pick([]model.Update{curl, pg, kernel})
		b, _, _ := w.Pick([]model.Update{curl, pg, kernel})
		if strings.Join(Names(a), " ") != strings.Join(Names(b), " ") {
			t.Errorf("%+v picks %v but goes out picking %v", c.s, Names(a), Names(b))
		}
	}
}
