// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"testing"
)

// The filter that narrows a page to one device is the same whatever the
// number of devices: a box to type a name in, and the first few that match
// to choose from, which before anything is typed are the first few there are.
func TestFinderOf(t *testing.T) {
	few := []pick{{ID: "a", Label: "alpha"}, {ID: "b", Label: "beta"}}
	if f := finderOf(few, "b", ""); !f.Many || len(f.Shown) != 2 || f.Shown[0].ID != "b" || f.Chosen != "b" || f.More != 0 {
		t.Errorf("a short list has the box to type in too, offers both and keeps the choice first: %+v", f)
	}
	if f := finderOf(few, "", "alp"); f.Chosen != "a" || len(f.Shown) != 1 {
		t.Errorf("a name typed narrows a short list as it does a long one: %+v", f)
	}
	var many []pick
	for i := 0; i < 400; i++ {
		many = append(many, pick{ID: fmt.Sprintf("id%03d", i), Label: fmt.Sprintf("web-%03d", i)})
	}
	many = append(many, pick{ID: "db", Label: "database-01"})
	if f := finderOf(many, "", ""); !f.Many || len(f.Shown) != pickAll || f.More != 401-pickAll || f.Chosen != "" {
		t.Errorf("a long list with nothing asked offers the first %d and says how many more there are: %d shown, %d more, chosen %q", pickAll, len(f.Shown), f.More, f.Chosen)
	}
	if f := finderOf(many, "id007", ""); len(f.Shown) != pickAll || f.Shown[0].Label != "web-007" || f.Chosen != "id007" {
		t.Errorf("a long list holds the device the page is narrowed to: %+v", f)
	}
	if f := finderOf(many, "", "DATABASE"); f.Chosen != "db" || len(f.Shown) != 1 {
		t.Errorf("a name only one device has narrows to that device, whatever its case: %+v", f)
	}
	f := finderOf(many, "", "web-0")
	if f.Chosen != "" || len(f.Shown) != pickAll || f.More != 100-pickAll {
		t.Errorf("several matches are listed, the first %d, and none is chosen: chosen %q, %d shown, %d more", pickAll, f.Chosen, len(f.Shown), f.More)
	}
	f = finderOf(many, "db", "web-00")
	if f.Chosen != "db" || len(f.Shown) != 11 || f.Shown[0].ID != "db" {
		t.Errorf("a device already chosen stays chosen and first while others are looked for: %+v", f)
	}
	if f := finderOf(many, "gone", "nothing has this"); f.Chosen != "gone" || len(f.Shown) != 0 {
		t.Errorf("an ID no device has is kept, so the page shows nothing rather than everything: %+v", f)
	}
}
