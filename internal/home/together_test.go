// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// paired is a computer on which 7-Zip cannot be updated without Notepad++.
type paired struct{ *pretend }

func (paired) Together(_ context.Context, chosen []model.Update) (map[string][]string, map[string]bool) {
	for _, u := range chosen {
		if u.Name == "7-Zip" {
			return map[string][]string{"winget": {"7-Zip", "Notepad++", "Something new"}}, nil
		}
	}
	return nil, nil
}

// What an update needs is installed with it, unless somebody excluded that,
// or keeps it for themselves and nobody asked.
func TestUpdatesThatBelongTogether(t *testing.T) {
	const other = "winget|Notepad++"
	for _, c := range []struct {
		why, way string
		want     int
	}{{"asked", Automatic, 2}, {"asked", Manual, 2}, {"asked", Excluded, 1}, {"schedule", Automatic, 2}, {"schedule", Manual, 1}} {
		p := computer()
		h, _ := open(t, p, "2026-12-25 15:40")
		h.machine = paired{p}
		if err := h.SetPolicy(other, c.way); err != nil {
			t.Fatal(err)
		}
		h.Look(context.Background())
		if err := h.Install(context.Background(), []string{"winget|7-Zip"}, c.why); err != nil {
			t.Fatal(err)
		}
		if len(h.kept.History) != c.want {
			t.Errorf("%s, the other %s: it installed %s, want %d", c.why, c.way, said(p), c.want)
		}
	}
}
