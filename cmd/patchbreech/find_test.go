// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"testing"
)

// The filter that narrows a page to one device lists every device while
// there are few, and beyond that only what was asked for.
func TestFinderOf(t *testing.T) {
	few := []pick{{ID: "a", Label: "alpha"}, {ID: "b", Label: "beta"}}
	if f := finderOf(few, "b", "anything"); f.Many || len(f.Shown) != 2 || f.Chosen != "b" {
		t.Errorf("a short list is shown whole with the choice kept: %+v", f)
	}
	var many []pick
	for i := 0; i < 400; i++ {
		many = append(many, pick{ID: fmt.Sprintf("id%03d", i), Label: fmt.Sprintf("web-%03d", i)})
	}
	many = append(many, pick{ID: "db", Label: "database-01"})
	if f := finderOf(many, "", ""); !f.Many || len(f.Shown) != 0 || f.Chosen != "" {
		t.Errorf("a long list with nothing asked lists nothing: %+v", f)
	}
	if f := finderOf(many, "id007", ""); len(f.Shown) != 1 || f.Shown[0].Label != "web-007" || f.Chosen != "id007" {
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
