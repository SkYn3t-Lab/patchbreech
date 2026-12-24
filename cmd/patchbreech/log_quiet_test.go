// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A warning made inside a scan, which no agent used to print, is written
// once when the agent lifts the quiet. The warning here is the one a scan
// on Arch makes when the security tracker cannot be reached.
func TestWarningMadeInAQuietScanIsWrittenAfterIt(t *testing.T) {
	quietLog(t)
	reset := func() {
		archTracker = kept{}
		archTrackerQuiet.until = time.Time{}
	}
	reset()
	defer reset()
	const warning = "Arch's security tracker could not be fetched"
	down := &archMachine{id: "arch"}

	// As agent.go has it: quiet, the scan, the quiet lifted, the report.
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

// The scan command prints its report on standard output, and nothing else
// goes there. An error made inside the scan is written at once, on
// standard error; the scan's routine lines, which are kept because the log
// stays quiet to the end, are written nowhere. So a report asked for as
// JSON can be read by a program whatever happened during the scan.
func TestScanPrintsItsReportAloneOnStandardOutput(t *testing.T) {
	quietLog(t)
	reset := func() {
		archTracker = kept{}
		archTrackerQuiet.until = time.Time{}
	}
	reset()
	defer reset()
	// A scan that says what a real one can: a warning from a kind of
	// update, routine lines, and an error.
	troubled := func(ctx context.Context, _ []Provider) model.Report {
		pacmanProvider{x: &archMachine{id: "arch"}}.fixed(ctx, parsePacman("curl 8.14.0-2 -> 8.22.0-1\n"))
		logs.Logf("info", "a routine line")
		logs.Logf("warn", "a warning")
		logs.Logf("error", "The engine did not answer")
		return model.Report{Hostname: "web-01", OS: "linux", Updates: []model.Update{{Provider: "pacman", Name: "curl", Current: "8.14.0-2", Target: "8.22.0-1"}}, Providers: []string{"pacman"}, Errors: map[string]string{}}
	}

	out, errs := printedBoth(t, func() { scanPrinted(context.Background(), nil, true, troubled) })
	var got model.Report
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("standard output is not the report alone: %v\n%s", err, out)
	}
	if got.Hostname != "web-01" || len(got.Updates) != 1 || got.Updates[0].Name != "curl" {
		t.Errorf("the report read back as %+v", got)
	}
	if strings.Contains(out, "level=") {
		t.Errorf("a line of the log is on standard output: %s", out)
	}
	if strings.Count(errs, "\n") != 1 || !strings.Contains(errs, "level=error") || !strings.Contains(errs, "The engine did not answer") {
		t.Errorf("standard error held %q, want the error and nothing else", errs)
	}
	if logs.HeldNow() != 3 {
		t.Errorf("%d routine line(s) are kept, want 3", logs.HeldNow())
	}

	// The report for a person, the same way.
	logs.Reset()
	reset()
	out, errs = printedBoth(t, func() { scanPrinted(context.Background(), nil, false, troubled) })
	if !strings.Contains(out, "1 pending on web-01") || strings.Contains(out, "level=") || strings.Count(errs, "The engine did not answer") != 1 || strings.Count(errs, "\n") != 1 {
		t.Errorf("standard output %q, standard error %q", out, errs)
	}
}

// printedBoth returns what do wrote to standard output and to standard
// error. Every line of the log that is written goes to standard output.
func printedBoth(t *testing.T, do func()) (string, string) {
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
	out, _ := printedBoth(t, do)
	return out
}

// quietLog gives one test a log with nothing kept and the usual level.
func quietLog(t *testing.T) {
	logs.Reset()
	t.Cleanup(logs.Reset)
}
