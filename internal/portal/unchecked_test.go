// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A device that could not check something is nowhere said or counted to be
// up to date: not in the counts, the devices they lead to, the numbers kept
// of the day, the tags made by rules, or the API.
func TestWhatCouldNotBeCheckedIsNotUpToDate(t *testing.T) {
	now := time.Now()
	report := func(errs map[string]string) *model.Report {
		return &model.Report{Hostname: "a", OS: "windows", Arch: "amd64", Providers: []string{"winget"}, Updates: []model.Update{}, Errors: errs, Interval: 3600}
	}
	devices := []Device{
		{ID: "a1", Name: "checked", LastSeen: now, Report: report(nil)},
		{ID: "b2", Name: "not-checked", LastSeen: now, Report: report(map[string]string{"winget": "no source answered"})},
	}
	if o := buildOverview(devices, nil, 0, now); o.Reporting != 2 || o.Current != 1 || o.Unchecked != 1 {
		t.Errorf("reporting %d, up to date %d, not checked %d; want 2, 1 and 1", o.Reporting, o.Current, o.Unchecked)
	}
	for what, want := range map[string]string{"current": "a1", "unchecked": "b2"} {
		if ids, _, ok := overviewOf(devices, now, "state", what); !ok || len(ids) != 1 || !ids[want] {
			t.Errorf("the devices counted as %s are %v, want %s alone", what, ids, want)
		}
	}
	rows, summary := deviceRows(devices, now)
	if rows[0].secure() != true || rows[1].secure() || !strings.Contains(summary, "On 1 device some kind of update could not be checked.") {
		t.Errorf("no security fix pending: %v and %v; the page says %q", rows[0].secure(), rows[1].secure(), summary)
	}
	clean := Rule{Clean: true}
	if !clean.matches(&devices[0]) || clean.matches(&devices[1]) {
		t.Error("the tag for devices that are up to date is on the wrong ones")
	}
	if got := apiDeviceOf(devices[1], true, true, true).Unchecked["winget"]; got != "no source answered" {
		t.Errorf("the API says of winget %q", got)
	}
}
