// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A log file that cannot be written to is noticed, the program carries
// on, and the file is written to again as soon as it can be: for the
// program's own log and for a device's.
func TestALogFileThatCannotBeWrittenIsNoticed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	defer Reset()
	if err := Setup("portal", "info", dir, 90); err != nil {
		t.Fatal(err)
	}
	lost := func() bool {
		logMu.Lock()
		defer logMu.Unlock()
		return logFileLost
	}
	day := time.Now().Format("2006-01-02")
	own := filepath.Join(dir, "portal-"+day+".log")
	device := filepath.Join(dir, "device-abc-"+day+".log")

	Logf("info", "First")
	if lost() {
		t.Fatal("a line that was written counted as lost")
	}
	// A folder where the device's file should be: it cannot be opened.
	if err := os.Mkdir(device, 0o700); err != nil {
		t.Fatal(err)
	}
	Append("device-abc", []string{"a line"})
	if !lost() {
		t.Error("a device's file that cannot be opened was not noticed")
	}
	if err := os.Remove(device); err != nil {
		t.Fatal(err)
	}
	Append("device-abc", []string{"a line"})
	if b, _ := os.ReadFile(device); lost() || string(b) != "a line\n" {
		t.Errorf("with the fault gone the device's line was not written: lost %v, file %q", lost(), b)
	}

	// The program's own file, on a new day whose file cannot be opened.
	tomorrow := time.Now().AddDate(0, 0, 1)
	logMu.Lock()
	logNow = func() time.Time { return tomorrow }
	logMu.Unlock()
	blocked := filepath.Join(dir, "portal-"+tomorrow.Format("2006-01-02")+".log")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	Logf("info", "Second")
	if !lost() {
		t.Error("the program's own file that cannot be opened was not noticed")
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	Logf("info", "Third")
	b, _ := os.ReadFile(blocked)
	if lost() || !strings.Contains(string(b), `msg="Third"`) || strings.Contains(string(b), `msg="Second"`) {
		t.Errorf("with the fault gone the next line was not written, or the lost one was: lost %v, file %q", lost(), b)
	}
	if b, _ := os.ReadFile(own); !strings.Contains(string(b), `msg="First"`) {
		t.Errorf("the first day's file: %q", b)
	}
}
