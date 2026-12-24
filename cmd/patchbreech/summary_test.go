// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The counts kept of a device's pending updates are the ones each page
// used to count for itself: what nothing holds back, the security fixes
// among it, what is held back, what names the version it brings, and by
// kind and by what installing takes.
func TestTheCountsKeptOfADevicesUpdates(t *testing.T) {
	held := model.Update{Provider: "apt", Name: "kernel", Current: "1", Target: "2", Security: true, Blocked: "held by the administrator"}
	list := []model.Update{
		{Provider: "apt", Name: "curl", Current: "1.0", Target: "1.1"},
		{Provider: "apt", Name: "openssl", Current: "3.0", Target: "3.1", Security: true},
		{Provider: "apt", Name: "mystery", Security: true}, // names no version
		{Provider: "snap", Name: "core", Current: "1", Target: "2"},
		held,
	}
	s := model.PendingSumOf(list)
	got := fmt.Sprintf("unblocked %d security %d blocked %d installable %d installable security %d kinds %v",
		s.Unblocked, s.Security, s.Blocked, s.Installable, s.InstallableSecurity, s.Kinds)
	if want := "unblocked 4 security 2 blocked 1 installable 3 installable security 1 kinds map[apt:3 snap:1]"; got != want {
		t.Errorf("the counts:\n  %s\nwant\n  %s", got, want)
	}
	// By what installing takes: each installable update, by its own class.
	takes := map[string]int{}
	for _, u := range list {
		if u.Target != "" && u.Blocked == "" {
			takes[model.ImpactOf(u).Class()]++
		}
	}
	if fmt.Sprint(s.Takes) != fmt.Sprint(takes) || len(takes) == 0 {
		t.Errorf("by what installing takes: %v, want %v", s.Takes, takes)
	}
	// A report with its counts gives those; one without gives its list's,
	// and no report at all gives noughts.
	kept := &model.Report{Updates: list, Sum: &model.PendingSum{Unblocked: 99}}
	if kept.Summed().Unblocked != 99 {
		t.Errorf("a report's kept counts were not the ones given")
	}
	if (&model.Report{Updates: list}).Summed().Unblocked != 4 {
		t.Errorf("a report without counts did not give its list's")
	}
	var none *model.Report
	if z := none.Summed(); z.Unblocked != 0 || z.Kinds == nil || z.Takes == nil {
		t.Errorf("no report gave %+v", z)
	}
}
