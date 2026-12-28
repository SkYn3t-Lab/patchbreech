// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// lists answers "winget list" with a text, and everything else with nothing.
type lists struct {
	text string
	err  error
}

func (l lists) Run(_ context.Context, _ string, args ...string) (string, error) {
	if len(args) > 0 && args[0] == "list" {
		return l.text, l.err
	}
	return "", nil
}

// The table is a real one: testdata/winget-upgrade-1.28.txt has the columns
// of "winget list" for the programs that also have an upgrade, with the
// progress winget draws before it and two names it shortened. After an
// install that reported a failure, a program listed at the version asked
// for or above it is there, one listed below it is not, and one the list
// does not name is left for a person to look at.
func TestWingetConfirmsFromItsOwnList(t *testing.T) {
	raw, err := os.ReadFile("testdata/winget-upgrade-1.28.txt")
	if err != nil {
		t.Fatal(err)
	}
	asked := []model.Update{
		{Provider: "winget", Name: "Microsoft.Teams", Current: "24000.1.1.1", Target: "24257.205.3165.2029"},     // listed at it
		{Provider: "winget", Name: "Example.ToolSet1", Current: "4.14.0", Target: "4.14.1"},                      // listed above it
		{Provider: "winget", Name: "Microsoft.WindowsAppRuntime.1.6", Current: "1.6.7", Target: "1.6.9"},         // listed below it
		{Provider: "winget", Name: "microsoft.vcredist.2015+.x64", Current: "14.0.0.0", Target: "14.36.32532.0"}, // another case of letters
		{Provider: "winget", Name: "Example.NotListed", Current: "1.0", Target: "2.0"},                           // not in the list
	}
	got := WingetProvider{lists{text: string(raw)}, ""}.Confirm(context.Background(), asked)
	for _, name := range []string{"Microsoft.Teams", "Example.ToolSet1", "microsoft.vcredist.2015+.x64"} {
		if v, spoke := got[name]; !spoke || !v.there {
			t.Errorf("%s: got %+v (spoke: %v), want it there", name, v, spoke)
		}
	}
	if v, spoke := got["Microsoft.WindowsAppRuntime.1.6"]; !spoke || v.there || !strings.Contains(v.why, "winget lists it at 1.6.7") || !strings.Contains(v.why, "1.6.9") {
		t.Errorf("a program still at its old version: got %+v (spoke: %v)", v, spoke)
	}
	if v, spoke := got["Example.NotListed"]; spoke {
		t.Errorf("a program the list does not name was spoken for: %+v", v)
	}
	if len(got) != 4 {
		t.Errorf("spoke for %d programs, want 4: %+v", len(got), got)
	}
}

// Versions that are not numbers cannot be put in order: the same words are
// the same version, and anything else is left for a person to look at.
func TestWingetConfirmLeavesWhatItCannotOrder(t *testing.T) {
	rows := []wingetListed{
		{Name: "One", ID: "Example.One", Version: "2024-R2"},
		{Name: "Two", ID: "Example.Two", Version: "2024-R2"},
		{Name: "Three", ID: "Example.Three", Version: "1.0"},
		{Name: "Three", ID: "Example.Three", Version: "3.0"},
	}
	got := wingetVouches(rows, []model.Update{
		{Name: "Example.One", Target: "2024-R2"},
		{Name: "Example.Two", Target: "2025-R1"},
		{Name: "Example.Three", Target: "2.5"}, // two copies side by side, one of them new enough
	})
	if v := got["Example.One"]; !v.there {
		t.Errorf("the same words as the version asked for: got %+v", v)
	}
	if v, spoke := got["Example.Two"]; spoke {
		t.Errorf("versions that cannot be ordered were spoken for: %+v", v)
	}
	if v := got["Example.Three"]; !v.there {
		t.Errorf("one copy at or above the version asked for: got %+v", v)
	}
}

// A winget that cannot be asked speaks for nothing.
func TestWingetConfirmSaysNothingWhenTheListFails(t *testing.T) {
	got := WingetProvider{lists{err: errors.New("exit status 0xc0000135")}, ""}.Confirm(context.Background(), []model.Update{{Name: "Example.One", Target: "1.0"}})
	if len(got) != 0 {
		t.Errorf("got %+v, want nothing", got)
	}
}

// The kind is asked at all: it is a Confirmer.
func TestWingetIsAskedAfterAFailedInstall(t *testing.T) {
	var p Provider = WingetProvider{lists{}, ""}
	if _, can := p.(Confirmer); !can {
		t.Fatal("winget is not asked what is installed after an install that reported a failure")
	}
}
