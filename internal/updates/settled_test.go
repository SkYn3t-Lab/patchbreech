// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// After an install, an update the scan no longer lists is installed; one
// it lists as installed and waiting for a restart is installed and said to
// wait; one it lists as before is still to be done, as is one whose newer
// version is what the scan lists.
func TestSettledAfterAnInstall(t *testing.T) {
	asked := []model.Update{
		{Provider: "windows-update", Name: "KB1", Current: "", Target: "one"},
		{Provider: "windows-update", Name: "KB2", Target: "two"},
		{Provider: "windows-update", Name: "KB3", Target: "three"},
		{Provider: "apt", Name: "curl", Current: "1", Target: "2"},
	}
	after := []model.Update{
		{Provider: "windows-update", Name: "KB2", Target: "two", Restart: "pending"},
		{Provider: "windows-update", Name: "KB3", Target: "three", Restart: "always"},
		{Provider: "apt", Name: "curl", Current: "2", Target: "3"},
		{Provider: "windows-update", Name: "KB9", Target: "nine", Restart: "pending"},
	}
	done, left := settledAfter(asked, after)
	if len(done) != 3 || len(left) != 1 || left[0].Name != "KB3" {
		t.Fatalf("done %+v, left %+v", done, left)
	}
	by := map[string]model.ItemResult{}
	for _, d := range done {
		by[d.Name] = d
	}
	if d := by["KB1"]; d.Status != "installed" || d.Detail != "" {
		t.Errorf("an update that is gone: %+v", d)
	}
	if d := by["KB2"]; d.Status != "installed" || d.Detail != waitsForRestart || d.To != "two" {
		t.Errorf("an update that waits for a restart: %+v", d)
	}
	if d := by["curl"]; d.Status != "installed" || d.From != "1" || d.To != "2" {
		t.Errorf("an update whose next version is now pending: %+v", d)
	}
	// The program went part of the way: that is told, and not tried again.
	shell := []model.Update{{Provider: "winget", Name: "Microsoft.PowerShell", Current: "7.6.6.0", Target: "7.7.1.0"}}
	for found, want := range map[string]string{"7.6.11.0": "7.6.11.0", "7.6.6.0": "", "7.6.5.0": "", "unknown": ""} {
		done, left := settledAfter(shell, []model.Update{{Provider: "winget", Name: "Microsoft.PowerShell", Current: found, Target: "7.7.1.0"}})
		if want == "" && (len(done) != 0 || len(left) != 1) {
			t.Errorf("found at %s: done %+v, left %+v", found, done, left)
		}
		if want != "" && (len(left) != 0 || len(done) != 1 || done[0].To != want || done[0].Status != "installed" || done[0].Detail == "") {
			t.Errorf("found at %s: done %+v, left %+v", found, done, left)
		}
	}
	if done, left := settledAfter(nil, after); len(done) != 0 || len(left) != 0 {
		t.Errorf("nothing asked for: %+v %+v", done, left)
	}
}

// winget's refusal to change the kind of an install is told in plain words,
// with its own after them.
func TestAnotherKindOfInstallInWords(t *testing.T) {
	err := &hostos.RanError{How: "winget.exe: exit status " + wingetOtherKind, Printed: "A newer version was found, but the install technology is different from the current version installed."}
	got := installDetail(WingetProvider{}, "Microsoft.PowerShell", "", err)
	if !strings.HasPrefix(got, wingetOtherKindWords) || !strings.Contains(got, "install technology is different") {
		t.Errorf("%q", got)
	}
}
