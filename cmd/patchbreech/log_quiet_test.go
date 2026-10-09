// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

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

// quietLog gives one test a log with nothing kept and the usual level, and
// puts back what it found.
func quietLog(t *testing.T) {
	min, now := logMin, logNow
	logQuiet, logOnError, logMin, logHeld, logHeldLost = false, false, 1, nil, 0
	t.Cleanup(func() { logQuiet, logOnError, logMin, logNow, logHeld, logHeldLost = false, false, min, now, nil, 0 })
}

// Lines made while the log is quiet come out when the quiet is lifted, in
// the order they were made, each with the time it was made and not the
// time it was written. An error is written at once. Only so many are kept:
// the oldest are dropped, and one line says how many.
func TestQuietLogKeepsOrderAndTimeAndIsBounded(t *testing.T) {
	quietLog(t)
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	tick := 0
	logNow = func() time.Time { return start.Add(time.Duration(tick) * time.Second) }

	logQuiet = true
	const over = 5
	during := printed(t, func() {
		for tick = 0; tick < logHeldMost+over; tick++ {
			level := "info"
			if tick%2 == 1 {
				level = "warn"
			}
			logf(level, fmt.Sprintf("kept line %d", tick))
		}
		logf("debug", "a line below the level asked for is dropped, not kept")
		logf("error", "an error is written at once")
	})
	if strings.Count(during, "\n") != 1 || !strings.Contains(during, "an error is written at once") {
		t.Errorf("during the quiet the log printed: %s", during)
	}
	tick = 3600
	lines := strings.Split(strings.TrimSpace(printed(t, logUnquiet)), "\n")
	if len(lines) != logHeldMost+1 {
		t.Fatalf("lifting the quiet printed %d line(s), want %d and one that counts the dropped", len(lines), logHeldMost)
	}
	if !strings.Contains(lines[0], "level=warn") || !strings.Contains(lines[0], fmt.Sprintf("dropped=%d", over)) || !strings.Contains(lines[0], fmt.Sprintf("kept=%d", logHeldMost)) {
		t.Errorf("the first line does not count what was dropped: %s", lines[0])
	}
	for i, l := range lines[1:] {
		n := over + i
		made := start.Add(time.Duration(n) * time.Second).Format(time.RFC3339)
		if !strings.Contains(l, fmt.Sprintf("msg=\"kept line %d\"", n)) || !strings.Contains(l, "time=\""+made+"\"") {
			t.Fatalf("line %d is %s, want kept line %d made at %s", i+1, l, n, made)
		}
	}
	if out := printed(t, logUnquiet); out != "" || logHeld != nil || logHeldLost != 0 {
		t.Errorf("a second lifting printed %q", out)
	}

	// Not quiet: written at once. And with everything asked for, a quiet
	// holds nothing back, as before.
	if out := printed(t, func() { logf("info", "at once") }); strings.Count(out, "at once") != 1 {
		t.Errorf("a line made while not quiet printed: %q", out)
	}
	logQuiet, logMin = true, 0
	if out := printed(t, func() { logf("debug", "everything was asked for") }); strings.Count(out, "everything was asked for") != 1 || len(logHeld) != 0 {
		t.Errorf("with everything asked for, a quiet line printed %q and %d were kept", out, len(logHeld))
	}
}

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
	logQuiet = true
	during := printed(t, func() {
		pacmanProvider{x: down}.fixed(context.Background(), parsePacman("curl 8.14.0-2 -> 8.22.0-1\n"))
	})
	if during != "" {
		t.Errorf("the quiet scan printed: %s", during)
	}
	lifted := printed(t, logUnquiet)
	after := printed(t, func() { logf("info", "Reported 1 pending update(s) from [pacman]") })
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
	troubled := func(ctx context.Context, _ []Provider) Report {
		pacmanProvider{x: &archMachine{id: "arch"}}.fixed(ctx, parsePacman("curl 8.14.0-2 -> 8.22.0-1\n"))
		logf("info", "a routine line")
		logf("warn", "a warning")
		logf("error", "The engine did not answer")
		return Report{Hostname: "web-01", OS: "linux", Updates: []Update{{Provider: "pacman", Name: "curl", Current: "8.14.0-2", Target: "8.22.0-1"}}, Providers: []string{"pacman"}, Errors: map[string]string{}}
	}

	out, errs := printedBoth(t, func() { scanPrinted(context.Background(), nil, true, troubled) })
	var got Report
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
	if len(logHeld) != 3 {
		t.Errorf("%d routine line(s) are kept, want 3", len(logHeld))
	}

	// The report for a person, the same way.
	logHeld = nil
	reset()
	out, errs = printedBoth(t, func() { scanPrinted(context.Background(), nil, false, troubled) })
	if !strings.Contains(out, "1 pending on web-01") || strings.Contains(out, "level=") || strings.Count(errs, "The engine did not answer") != 1 || strings.Count(errs, "\n") != 1 {
		t.Errorf("standard output %q, standard error %q", out, errs)
	}
}

// An agent, a portal and a gateway write the log to standard output, where
// their service managers read it: an error there is written at once, quiet
// or not, and nothing goes to standard error.
func TestTheLogOfAServiceStaysOnStandardOutput(t *testing.T) {
	quietLog(t)
	logQuiet = true
	out, errs := printedBoth(t, func() {
		logf("warn", "a warning")
		logf("error", "an error")
	})
	if strings.Count(out, "an error") != 1 || strings.Contains(out, "a warning") || errs != "" {
		t.Errorf("while quiet: standard output %q, standard error %q", out, errs)
	}
	out, errs = printedBoth(t, logUnquiet)
	if strings.Count(out, "a warning") != 1 || errs != "" {
		t.Errorf("when the quiet lifted: standard output %q, standard error %q", out, errs)
	}
}
