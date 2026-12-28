// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// leaving is a computer on which uninstalled programs leave folders.
type leaving struct {
	*pretend
	left  []updates.Leftover
	asked [][]string
}

func (l *leaving) Leftovers(names, makers, others []string) []updates.Leftover {
	l.asked = append(l.asked, names, makers, others)
	return l.left
}

func TestWhatIsLeftBehind(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"one", "two", "three"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p := &leaving{pretend: computer(), left: []updates.Leftover{{Place: base, Within: "one", Files: 3, Size: 9}, {Place: base, Within: "two"}}}
	p.software = []model.Package{{Kind: "windows", Name: "7-Zip 26.01 (x64)", ID: "7zip.7zip", Version: "26.01"}, {Kind: "windows", Name: "Other Tool", ID: "Example.Other"}}
	p.stays = map[string]bool{"Other Tool": true}
	h, err := Open(filepath.Join(t.TempDir(), "home.json"), p, func() time.Time { return day(t, "2026-12-25 15:40") })
	if err != nil {
		t.Fatal(err)
	}
	h.kept.SetUp = true
	h.Look(context.Background())
	uninstall := func(key string) {
		t.Helper()
		if err := h.Uninstall(context.Background(), key); err != nil {
			t.Fatal(err)
		}
		for range 200 {
			if h.State().Removing == "" {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(20 * time.Millisecond) // what follows it
	}

	uninstall("winget|Example.Other") // which stays
	if len(h.State().Left) != 0 || len(p.asked) != 0 {
		t.Error("folders of a program that is still there were looked for")
	}
	uninstall("winget|7zip.7zip")
	left := h.State().Left
	if len(left) != 1 || left[0].Title != "7-Zip" || len(left[0].Folders) != 2 {
		t.Fatalf("left behind: %+v", left)
	}
	if !slices.Contains(p.asked[0], "7-Zip 26.01 (x64)") || !slices.Equal(p.asked[1], []string{"7zip"}) || !slices.Contains(p.asked[2], "Other Tool") {
		t.Errorf("it was asked with %q", p.asked)
	}

	one, three := filepath.Join(base, "one"), filepath.Join(base, "three")
	for _, paths := range [][]string{nil, {three}, {one, three}, {base}} {
		if h.DeleteLeft("winget|7zip.7zip", paths) == nil {
			t.Errorf("%v was deleted", paths)
		}
	}
	if err := h.DeleteLeft("winget|7zip.7zip", []string{one}); err != nil {
		t.Fatal(err)
	}
	for name, stays := range map[string]bool{"one": false, "two": true, "three": true} {
		if _, err := os.Stat(filepath.Join(base, name)); (err == nil) != stays {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(h.State().Left) != 0 {
		t.Error("the folders that were kept are asked about again")
	}
}
