// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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
	Reset()
	t.Cleanup(Reset)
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

	Quiet = true
	const over = 5
	during := printed(t, func() {
		for tick = 0; tick < logHeldMost+over; tick++ {
			level := "info"
			if tick%2 == 1 {
				level = "warn"
			}
			Logf(level, fmt.Sprintf("kept line %d", tick))
		}
		Logf("debug", "a line below the level asked for is dropped, not kept")
		Logf("error", "an error is written at once")
	})
	if strings.Count(during, "\n") != 1 || !strings.Contains(during, "an error is written at once") {
		t.Errorf("during the quiet the log printed: %s", during)
	}
	tick = 3600
	lines := strings.Split(strings.TrimSpace(printed(t, Unquiet)), "\n")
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
	if out := printed(t, Unquiet); out != "" || logHeld != nil || logHeldLost != 0 {
		t.Errorf("a second lifting printed %q", out)
	}

	// Not quiet: written at once. And with everything asked for, a quiet
	// holds nothing back, as before.
	if out := printed(t, func() { Logf("info", "at once") }); strings.Count(out, "at once") != 1 {
		t.Errorf("a line made while not quiet printed: %q", out)
	}
	Quiet, logMin = true, 0
	if out := printed(t, func() { Logf("debug", "everything was asked for") }); strings.Count(out, "everything was asked for") != 1 || len(logHeld) != 0 {
		t.Errorf("with everything asked for, a quiet line printed %q and %d were kept", out, len(logHeld))
	}
}

// An agent, a portal and a gateway write the log to standard output, where
// their service managers read it: an error there is written at once, quiet
// or not, and nothing goes to standard error.
func TestTheLogOfAServiceStaysOnStandardOutput(t *testing.T) {
	quietLog(t)
	Quiet = true
	out, errs := printedBoth(t, func() {
		Logf("warn", "a warning")
		Logf("error", "an error")
	})
	if strings.Count(out, "an error") != 1 || strings.Contains(out, "a warning") || errs != "" {
		t.Errorf("while quiet: standard output %q, standard error %q", out, errs)
	}
	out, errs = printedBoth(t, Unquiet)
	if strings.Count(out, "a warning") != 1 || errs != "" {
		t.Errorf("when the quiet lifted: standard output %q, standard error %q", out, errs)
	}
}

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"Authorization: Bearer abc123.def456":           "Authorization: [hidden] [hidden]",
		"patchbreech agent --enroll 0123abcd --once":    "patchbreech agent --enroll [hidden] --once",
		"curl -d password=hunter2&name=alex":            "curl -d password=[hidden]&name=alex",
		`{"token": "s3cr3t", "host": "a"}`:              `{"token": "[hidden]", "host": "a"}`,
		"fetch https://user:pa55@repo.example/x":        "fetch https://user:[hidden]@repo.example/x",
		"apt-get install -y curl openssl":               "apt-get install -y curl openssl",
		"Reported 3 pending update(s) from [apt snap]":  "Reported 3 pending update(s) from [apt snap]",
		"dnf upgrade --setopt=api_key=ZZZ kernel":       "dnf upgrade --setopt=api_key=[hidden] kernel",
		"the administrator token is in /data/admin-tok": "the administrator token is in /data/admin-tok",
	} {
		if got := Redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogDailyFilesAndRetention(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	defer Reset()
	if err := Setup("portal", "loud", dir, 90); err == nil {
		t.Error("an unknown level was accepted")
	}
	if err := Setup("portal", "info", dir, 0); err == nil {
		t.Error("keeping logs for no days was accepted")
	}
	if err := Setup("portal", "warn", dir, 90); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	logNow = func() time.Time { return day }

	Logf("debug", "kept in memory only", "command", "apt-get update")
	Logf("warn", "written out", "why", "two words")
	file := filepath.Join(dir, "portal-2026-03-01.log")
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), "kept in memory only") || !strings.Contains(string(b), `msg="written out" why="two words"`) {
		t.Errorf("the day's file holds %q", b)
	}
	if st, _ := os.Stat(file); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("log file mode is %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(dir); runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Errorf("log folder mode is %v", st.Mode().Perm())
	}
	// Memory keeps every level, and can be read back by level.
	if all := strings.Join(Tail(0, "debug"), "\n"); !strings.Contains(all, "kept in memory only") {
		t.Error("the debug line was not kept in memory")
	}
	if got := Tail(1, "debug"); len(got) != 1 || !strings.Contains(got[0], "written out") {
		t.Errorf("the newest line is %v", got)
	}

	// A device's lines go to a file of that device's own.
	Append("device-abc", []string{`time="x" level=debug msg="Ran a command"`, `time="x" level=error msg="broke"`})
	if got := Read("device-abc", "2026-03-01", "error", 0); len(got) != 1 || !strings.Contains(got[0], "broke") {
		t.Errorf("reading a device's day by level gave %v", got)
	}
	if got := Read("device-abc", "../../etc/passwd", "debug", 0); got != nil {
		t.Errorf("a day that is not a date was read: %v", got)
	}

	// Ninety-one days later the first day's files are deleted; ninety days later they are not.
	day = day.AddDate(0, 0, 90)
	Logf("error", "ninety days on")
	if _, err := os.Stat(file); err != nil {
		t.Error("a file exactly ninety days old was deleted")
	}
	day = day.AddDate(0, 0, 1)
	Logf("error", "ninety-one days on")
	if _, err := os.Stat(file); err == nil {
		t.Error("the portal's file older than ninety days was kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "device-abc-2026-03-01.log")); err == nil {
		t.Error("the device's file older than ninety days was kept")
	}
	if got := DaysOf("portal"); len(got) != 2 || got[0] != "2026-05-31" || got[1] != "2026-05-30" {
		t.Errorf("the days kept are %v", got)
	}
	// Shortening the time deletes at once.
	SetDays(1)
	if got := DaysOf("portal"); len(got) != 2 {
		t.Errorf("one day back was not kept: %v", got)
	}
	day = day.AddDate(0, 0, 1)
	SetDays(2)
	SetDays(1)
	if got := DaysOf("portal"); len(got) != 1 || got[0] != "2026-05-31" {
		t.Errorf("after shortening, the days kept are %v", got)
	}
}

func TestLogSinceSendsEachLineOnce(t *testing.T) {
	defer Reset()
	_, start := Since(0)
	Logf("debug", "first")
	Logf("info", "second")
	lines, newest := Since(start)
	if len(lines) != 2 || !strings.Contains(lines[0], "first") || !strings.Contains(lines[1], "second") {
		t.Fatalf("logSince gave %v", lines)
	}
	Logf("warn", "third")
	lines, _ = Since(newest)
	if len(lines) != 1 || !strings.Contains(lines[0], "third") {
		t.Errorf("the second batch is %v", lines)
	}
}
