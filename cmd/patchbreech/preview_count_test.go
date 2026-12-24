// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What a policy would install on a device, counted from the device's
// counts, is what choosing from the device's list gives: for every choice
// that says it can be counted so, over a list with every kind of update
// in it. And a choice that needs the list says so.
func TestAPolicysCountIsWhatItsChoiceWouldPick(t *testing.T) {
	var list []model.Update
	for _, kind := range []string{"apt", "snap", "windows-update", "container"} {
		for i, name := range []string{"curl", "openssl", "linux-image-generic", "postgresql-16", "libc6", "KB5000001"} {
			u := model.Update{Provider: kind, Name: name, Current: "1.0", Target: "1.1", Security: i%2 == 1}
			switch i % 3 {
			case 1:
				u.Current, u.Target = "1.9", "2.0" // a new major version
			case 2:
				u.Restart = "always"
			}
			list = append(list, u)
		}
		list = append(list,
			model.Update{Provider: kind, Name: "held", Current: "1", Target: "2", Security: true, Blocked: "held by the administrator"},
			model.Update{Provider: kind, Name: "nameless", Security: true})
	}
	sum := model.PendingSumOf(list)
	classes := map[string]bool{}
	for class := range sum.Takes {
		classes[class] = true
	}
	if len(classes) < 2 {
		t.Fatalf("the list has updates of %d classes of what installing takes; the test needs several: %v", len(classes), sum.Takes)
	}
	tried := 0
	for _, mode := range []string{"all", "security", "none", ""} {
		for _, only := range []string{"", "routine", "no-hands"} {
			for _, kinds := range [][]string{nil, {"apt"}, {"snap", "container"}, {"no-such-kind"}} {
				for _, joined := range []bool{false, true} {
					s := model.Selection{Mode: mode, Only: only, Providers: kinds}
					if joined && only != "" && mode != "" {
						s = model.Selection{Mode: mode + "+" + only, Providers: kinds}
					}
					if !s.Countable(0) {
						t.Errorf("%+v says it cannot be counted from a device's counts", s)
						continue
					}
					chosen, _, _ := s.Pick(list)
					if got := s.Count(sum); got != len(chosen) {
						t.Errorf("%+v: counted %d, and choosing from the list gives %d", s, got, len(chosen))
					}
					tried++
				}
			}
		}
	}
	if all, _, _ := (model.Selection{Mode: "all"}).Pick(list); len(all) == 0 || tried < 40 {
		t.Fatalf("the test chose nothing, or tried %d choices", tried)
	}
	for what, s := range map[string]model.Selection{
		"by a pattern":             {Mode: "match", Match: "lib*"},
		"by a list of names":       {Mode: "manual", Items: []model.Item{{Provider: "apt", Name: "curl"}}},
		"with names never to take": {Mode: "all", Exclude: []string{"linux-*"}},
		"with updates to leave":    {Mode: "all", Young: []string{"apt|curl"}},
	} {
		if s.Countable(0) {
			t.Errorf("a choice %s says it can be counted without the list", what)
		}
	}
	if (model.Selection{Mode: "all"}).Countable(3) {
		t.Error("a policy that waits three days says it can be counted without the list")
	}
	if got := fmt.Sprint((model.Selection{Mode: "all"}).Count(model.PendingSumOf(nil))); got != "0" {
		t.Errorf("of no updates a choice of all counts %s", got)
	}
}
