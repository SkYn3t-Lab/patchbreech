// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// saysRunner is a machine whose winget answers every question the same way.
type saysRunner struct {
	out string
	err error
}

func (s saysRunner) Run(_ context.Context, _ string, args ...string) (string, error) {
	return s.out, s.err
}

func recorded(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// What winget 1.29.380 printed on two Windows 11 machines on 2026-12-23,
// each time ending with status 0. On the first it could not use its own
// source and then said that nothing has an update: nobody knows whether
// anything has. The second is a whole answer.
func TestWingetSourceThatFailedIsNotAnEmptyList(t *testing.T) {
	failed, whole := recorded(t, "winget-source-failed.txt"), recorded(t, "winget-upgrade-1.29.txt")
	none := "No installed package found matching input criteria.\r\n"
	for _, c := range []struct {
		name, out string
		err       error
		found     int
		says      string
	}{
		{"its own source failed, status 0", failed, nil, 0, "results will not be included: winget"},
		{"its own source failed, with an error status", failed, errors.New("exit status 0x8a150014"), 0, "results will not be included: winget"},
		{"one source failed and the other answered", "Failed when searching source; results will not be included: msstore\r\n" + whole, nil, 7, "results will not be included: msstore"},
		{"its copy of a source is an old one", "Failed in attempting to update the source: winget\r\n" + whole, nil, 7, "Failed in attempting to update the source: winget"},
		{"a spinner before the words", "  - \r   \\ \rFailed when searching source; results will not be included: winget\r\n" + none, nil, 0, "results will not be included: winget"},
		{"a whole answer", whole, nil, 7, ""},
		{"nothing pending", none, nil, 0, ""},
		{"nothing pending, with an error status", none, errors.New("exit status 0x8a150014"), 0, ""},
		{"nothing pending, in the other words", "No available upgrade found.\r\n", nil, 0, ""},
		{"another language", "Es wurde kein installiertes Paket gefunden, das den Eingabekriterien entspricht.\r\n", nil, 0, "neither a list of updates nor word that there are none"},
		{"no answer at all", "", nil, 0, "neither a list of updates nor word that there are none"},
		{"winget itself failed", "", errors.New("exit status 5"), 0, "exit status 5"},
	} {
		got, err := wingetProvider{saysRunner{c.out, c.err}, ""}.Scan(context.Background())
		if len(got) != c.found {
			t.Errorf("%s: %d updates, want %d", c.name, len(got), c.found)
		}
		if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: the scan says %v, want words with %q", c.name, err, c.says)
		}
	}
}

// halfChecked is a kind of update whose scan finds what it is given and
// cannot say that this is everything.
type halfChecked struct {
	found []model.Update
	err   error
}

func (halfChecked) Name() string                                   { return "winget" }
func (halfChecked) Present(context.Context) bool                   { return true }
func (h halfChecked) Scan(context.Context) ([]model.Update, error) { return h.found, h.err }

// A job that could not check what it was to install has not done what it
// was made for, even when nothing it tried failed.
func TestAJobThatCouldNotCheckDoesNotEndAsDone(t *testing.T) {
	job := model.Task{Steps: []model.Step{{Kind: "apply", Name: "Install", Select: &model.Selection{Mode: "all"}}}}
	state, results := runTask(context.Background(), job, model.Caps{Root: true}, host{list: []Provider{halfChecked{err: errors.New("no source answered")}}})
	if state != "failed" || !strings.Contains(results[0].Output, "winget could not be checked before installing") || !strings.Contains(results[0].Output, "no source answered") {
		t.Errorf("the job ended as %s and says %q", state, results[0].Output)
	}
	if state, _ := runTask(context.Background(), job, model.Caps{Root: true}, host{list: []Provider{halfChecked{}}}); state != "done" {
		t.Errorf("with everything checked and nothing pending the job ended as %s", state)
	}
}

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
