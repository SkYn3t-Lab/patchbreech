// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A search of a day's log reads the whole file, counts every line that
// holds the text at the level asked for or above, and gives the newest.
func TestALogIsSearchedWholeForADay(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	defer logReset()
	if err := logSetup("portal", "info", dir, 90); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i := 0; i < 6000; i++ {
		level, what := "info", "ordinary"
		switch {
		case i%1000 == 7:
			level, what = "error", "The Needle broke"
		case i%10 == 3:
			level, what = "debug", "a needle in passing"
		case i%2 == 0:
			what = "needle number"
		}
		fmt.Fprintf(&b, "time=\"2026-01-02T10:00:00Z\" level=%s msg=\"%s %04d\"\n", level, what, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "portal-2026-01-02.log"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	// At info and above: every even line that is not a debug or an error
	// one, and the six errors; debug lines are left out.
	lines, found := logFind("portal", "2026-01-02", "info", "NEEDLE", 5)
	if found != 3006 || len(lines) != 5 {
		t.Fatalf("at info: %d lines hold it and %d are given, want 3006 and 5", found, len(lines))
	}
	if !strings.Contains(lines[4], "needle number 5998") || !strings.Contains(lines[0], "needle number 5990") {
		t.Errorf("the newest five, oldest first: %v", lines)
	}
	if lines, found := logFind("portal", "2026-01-02", "error", "needle", 100); found != 6 || len(lines) != 6 || !strings.Contains(lines[5], "The Needle broke 5007") {
		t.Errorf("at error: %d lines, the last %v", found, lines)
	}
	if _, found := logFind("portal", "2026-01-02", "debug", "needle", 10); found != 3606 {
		t.Errorf("at debug: %d lines hold it, want 3606", found)
	}
	if lines, found := logFind("portal", "2026-01-02", "info", "nothing holds this", 10); found != 0 || len(lines) != 0 {
		t.Errorf("text no line holds: %d", found)
	}
	// A day there is no file for, and a day that is not one.
	if _, found := logFind("portal", "2026-01-03", "info", "needle", 10); found != 0 {
		t.Errorf("a day with no file: %d", found)
	}
	if _, found := logFind("portal", "../../etc/passwd", "info", "root", 10); found != 0 {
		t.Errorf("a day that is not one: %d", found)
	}
}
