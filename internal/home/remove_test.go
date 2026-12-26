// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package home

import (
	"context"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// settled waits until nothing is being uninstalled or installed anew.
func settled(t *testing.T, h *Home) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if h.State().Removing == "" {
			return
		}
	}
	t.Fatal("the uninstall never ended")
}

func program(h *Home, key string) *Program {
	for _, p := range h.Programs() {
		if p.Key == key {
			return &p
		}
	}
	return nil
}

func TestAProgramIsUninstalledAndInstalledAgain(t *testing.T) {
	p := computer()
	p.software = []model.Package{
		{Kind: "windows", Name: "Notepad++", Version: "8.8", ID: "Notepad++.Notepad++"},
		{Kind: "windows", Name: "Old Tool", Version: "1"},
		{Kind: "windows", Name: "Stubborn", Version: "3"},
		{Kind: "windows", Name: "Microsoft Edge WebView2 Runtime", Version: "158"},
		{Kind: "windows", Name: "Intel(R) Graphics Driver", Version: "31"},
		{Kind: "file", Name: "tool.exe", Version: "1"},
	}
	p.stays = map[string]bool{"Stubborn": true}
	h, _ := open(t, p, "2026-12-25 10:00")
	ctx := context.Background()
	h.Look(ctx)

	// What this program's own window is drawn with, drivers, files put there
	// by hand and the system itself are not for uninstalling.
	for key, want := range map[string]bool{"winget|Notepad++.Notepad++": true, "windows|Old Tool": true, "windows|Stubborn": true, "system|": false} {
		if got := program(h, key); got == nil || got.Removable != want {
			t.Errorf("%s: removable is not %v: %+v", key, want, got)
		}
	}
	for _, q := range h.Programs() {
		if q.Removable && (q.Kind == driver || q.Kind == system || q.Kind == group || q.Name == "tool.exe" || q.Name == "Microsoft Edge WebView2 Runtime") {
			t.Errorf("%s can be uninstalled, and must not", q.Name)
		}
	}
	if err := h.Uninstall(ctx, "system|"); err == nil {
		t.Error("the system was accepted for uninstalling")
	}
	if err := h.Uninstall(ctx, "windows|Nothing"); err == nil {
		t.Error("a program that is not there was accepted")
	}

	// One that goes: it is gone from the software, and the history says so.
	if err := h.Uninstall(ctx, "winget|Notepad++.Notepad++"); err != nil {
		t.Fatal(err)
	}
	if err := h.Uninstall(ctx, "windows|Old Tool"); err == nil {
		t.Error("a second uninstall began while the first was going on")
	}
	if err := h.Begin(ctx, []string{"winget|7-Zip"}); err == nil {
		t.Error("an installation began while a program was being uninstalled")
	}
	settled(t, h)
	if program(h, "winget|Notepad++.Notepad++") != nil {
		t.Error("the program is still listed")
	}
	lines, _ := h.History(0, 10)
	if e := lines[0]; e.Status != "removed" || e.Why != "uninstall" || e.Provider != "winget" || e.Name != "Notepad++.Notepad++" || e.Title != "Notepad++" || e.From != "8.8" {
		t.Errorf("the history has %+v", e)
	}

	// One whose uninstaller leaves it: that is a failure, whatever it said.
	if err := h.Uninstall(ctx, "windows|Stubborn"); err != nil {
		t.Fatal(err)
	}
	settled(t, h)
	lines, _ = h.History(0, 10)
	if e := lines[0]; e.Status != "failed" || e.Detail == "" || e.Output != "the uninstaller said no" || program(h, "windows|Stubborn") == nil {
		t.Errorf("the history has %+v", e)
	}

	// Only what was uninstalled from here, and has a source, is installed again.
	if err := h.Reinstall(ctx, "windows|Stubborn"); err == nil {
		t.Error("a program that was never uninstalled was accepted")
	}
	if err := h.Reinstall(ctx, "winget|Git.Git"); err == nil {
		t.Error("a program the history does not know was accepted")
	}
	if err := h.Reinstall(ctx, "winget|Notepad++.Notepad++"); err != nil {
		t.Fatal(err)
	}
	settled(t, h)
	lines, _ = h.History(0, 10)
	if e := lines[0]; e.Status != "reinstalled" || e.Why != "reinstall" || program(h, "winget|Notepad++.Notepad++") == nil {
		t.Errorf("the history has %+v", e)
	}
	if err := h.Reinstall(ctx, "winget|Notepad++.Notepad++"); err == nil {
		t.Error("a program that is there again was installed once more")
	}
}
