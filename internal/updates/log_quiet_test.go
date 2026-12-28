// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// A warning made inside a scan, which no agent used to print, is written
// once when the agent lifts the quiet. The warning here is the one a scan
// on Arch makes when the security tracker cannot be reached.
func TestWarningMadeInAQuietScanIsWrittenAfterIt(t *testing.T) {
	QuietLog(t)
	reset := func() {
		archTracker = kept{}
		archTrackerQuiet.until = time.Time{}
	}
	reset()
	defer reset()
	const warning = "Arch's security tracker could not be fetched"
	down := &archMachine{id: "arch"}

	// As internal/agent/agent.go has it: quiet, the scan, the quiet lifted, the report.
	logs.Quiet = true
	during := printed(t, func() {
		pacmanProvider{x: down}.fixed(context.Background(), parsePacman("curl 8.14.0-2 -> 8.22.0-1\n"))
	})
	if during != "" {
		t.Errorf("the quiet scan printed: %s", during)
	}
	lifted := printed(t, logs.Unquiet)
	after := printed(t, func() { logs.Logf("info", "Reported 1 pending update(s) from [pacman]") })
	if strings.Count(lifted, warning) != 1 || !strings.Contains(lifted, "level=warn") || strings.Count(lifted, "\n") != 1 {
		t.Errorf("lifting the quiet printed: %q", lifted)
	}
	if strings.Contains(after, warning) || strings.Count(after, "\n") != 1 {
		t.Errorf("the line after the quiet printed: %q", after)
	}
}

// PrintedBoth returns what do wrote to standard output and to standard
// error. Every line of the log that is written goes to standard output.
func PrintedBoth(t *testing.T, do func()) (string, string) {
	t.Helper()
	wasOut, wasErr := os.Stdout, os.Stderr
	read := func(to **os.File) (func() string, func()) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		*to = w
		got := make(chan string)
		// Read while do runs: a pipe holds only so much.
		go func() {
			b, _ := io.ReadAll(r)
			r.Close()
			got <- string(b)
		}()
		return func() string { return <-got }, func() { w.Close() }
	}
	out, closeOut := read(&os.Stdout)
	errs, closeErr := read(&os.Stderr)
	do()
	os.Stdout, os.Stderr = wasOut, wasErr
	closeOut()
	closeErr()
	return out(), errs()
}

// printed returns what do wrote to standard output.
func printed(t *testing.T, do func()) string {
	t.Helper()
	out, _ := PrintedBoth(t, do)
	return out
}

// QuietLog gives one test a log with nothing kept and the usual level.
func QuietLog(t *testing.T) {
	logs.Reset()
	t.Cleanup(logs.Reset)
}
