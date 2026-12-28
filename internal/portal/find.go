// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Narrowing a page to one device out of a list that may be very long. A
// page used to offer every device in one list to choose from, which nobody
// can read at a thousand and which is a page too large to send at a
// million.
//
// Up to pickAll devices the list is whole, as it always was. Beyond that
// it holds only the device the page is narrowed to, and a box beside it
// takes part of a name: one match narrows the page to that device at once,
// several are put in the list to choose from. It needs no script.

// finder is one such filter, as a page shows it.
type finder struct {
	// Shown is what the list offers and Chosen the ID the page is narrowed
	// to, which is first in Shown when there are too many to list whole.
	Shown  []pick
	Chosen string
	// Many says there are too many to list whole, so there is a box to
	// type part of a name in; Want is what was typed, and More how many
	// matches there are beyond the ones listed.
	Many bool
	Want string
	More int
}

// finderOf makes the filter from every device there is, the ID the page
// is narrowed to and what was typed. A name typed that only one device
// has narrows the page to that device: the ID to narrow to is Chosen.
func finderOf(all []pick, chosen, want string) finder {
	f := finder{Chosen: chosen, Many: true, Want: want}
	// With nothing typed the first few are offered, so that a small
	// fleet is chosen from at a glance and a large one shows what typing
	// will narrow.
	found := all
	if want != "" {
		found = matching(all, want)
		if len(found) == 1 && chosen == "" {
			f.Chosen = found[0].ID
		}
	}
	for _, c := range all {
		if c.ID == f.Chosen {
			f.Shown = append(f.Shown, c)
		}
	}
	for _, c := range found {
		if c.ID == f.Chosen {
			continue
		}
		if len(f.Shown) >= pickAll {
			f.More++
			continue
		}
		f.Shown = append(f.Shown, c)
	}
	return f
}
