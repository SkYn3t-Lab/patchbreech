// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"strings"
	"testing"
)

// A winget that could not find a file it needs says so in words, and names
// the Visual C++ runtime when that is what is missing. Any other failure,
// and no failure, are left as they are.
func TestWingetSaysWhyItCouldNotStart(t *testing.T) {
	there, missing := func() bool { return true }, func() bool { return false }
	if wingetWhy(nil, missing) != nil {
		t.Error("no failure was made one")
	}
	other := errors.New("winget.exe: exit status 1: No applicable upgrade found")
	if got := wingetWhy(other, missing); got != other {
		t.Errorf("another failure was reworded: %v", got)
	}
	gone := errors.New(`C:\Program Files\WindowsApps\Microsoft.DesktopAppInstaller_1.26.510.0_x64__8wekyb3d8bbwe\winget.exe: exit status 0xc0000135`)
	got := wingetWhy(gone, missing)
	for _, want := range []string{"winget could not start", "vcruntime140.dll", "Microsoft Visual C++ Redistributable (x64)", "system account", "Other kinds of update were still checked"} {
		if got == nil || !strings.Contains(got.Error(), want) {
			t.Errorf("with the runtime missing, the words lack %q: %v", want, got)
		}
	}
	if strings.Contains(got.Error(), "0xc0000135") || strings.Contains(got.Error(), "WindowsApps") {
		t.Errorf("the words still carry the bare status or the path: %v", got)
	}
	got = wingetWhy(errors.New("winget.exe: exit status 0xC0000135"), there)
	if got == nil || strings.Contains(got.Error(), "Redistributable") || !strings.Contains(got.Error(), "0xc0000135") || !strings.Contains(got.Error(), "system account") {
		t.Errorf("with the runtime there, the words blame it or say too little: %v", got)
	}
}
