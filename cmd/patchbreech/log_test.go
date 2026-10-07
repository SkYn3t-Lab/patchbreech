// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"Authorization: Bearer abc123.def456":           "Authorization: [hidden] [hidden]",
		"patchbreech agent --enrol 0123abcd --once":     "patchbreech agent --enrol [hidden] --once",
		"curl -d password=hunter2&name=alex":            "curl -d password=[hidden]&name=alex",
		`{"token": "s3cr3t", "host": "a"}`:              `{"token": "[hidden]", "host": "a"}`,
		"fetch https://user:pa55@repo.example/x":        "fetch https://user:[hidden]@repo.example/x",
		"apt-get install -y curl openssl":               "apt-get install -y curl openssl",
		"Reported 3 pending update(s) from [apt snap]":  "Reported 3 pending update(s) from [apt snap]",
		"dnf upgrade --setopt=api_key=ZZZ kernel":       "dnf upgrade --setopt=api_key=[hidden] kernel",
		"the administrator token is in /data/admin-tok": "the administrator token is in /data/admin-tok",
	} {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

// logReset puts the logger back as a program starts with it.
func logReset() {
	logMu.Lock()
	if logOut != nil {
		logOut.Close()
	}
	logOut, logDir, logDay, logMin, logDays, logNow, logName = nil, "", "", 1, defaultLogDays, time.Now, "patchbreech"
	logMu.Unlock()
}

func TestLogDailyFilesAndRetention(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	defer logReset()
	if err := logSetup("portal", "loud", dir, 90); err == nil {
		t.Error("an unknown level was accepted")
	}
	if err := logSetup("portal", "info", dir, 0); err == nil {
		t.Error("keeping logs for no days was accepted")
	}
	if err := logSetup("portal", "warn", dir, 90); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	logNow = func() time.Time { return day }

	logf("debug", "kept in memory only", "command", "apt-get update")
	logf("warn", "written out", "why", "two words")
	file := filepath.Join(dir, "portal-2026-03-01.log")
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), "kept in memory only") || !strings.Contains(string(b), `msg="written out" why="two words"`) {
		t.Errorf("the day's file holds %q", b)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Errorf("log file mode is %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Errorf("log folder mode is %v", st.Mode().Perm())
	}
	// Memory keeps every level, and can be read back by level.
	if all := strings.Join(logTail(0, "debug"), "\n"); !strings.Contains(all, "kept in memory only") {
		t.Error("the debug line was not kept in memory")
	}
	if got := logTail(1, "debug"); len(got) != 1 || !strings.Contains(got[0], "written out") {
		t.Errorf("the newest line is %v", got)
	}

	// A device's lines go to a file of that device's own.
	logAppend("device-abc", []string{`time="x" level=debug msg="Ran a command"`, `time="x" level=error msg="broke"`})
	if got := logRead("device-abc", "2026-03-01", "error", 0); len(got) != 1 || !strings.Contains(got[0], "broke") {
		t.Errorf("reading a device's day by level gave %v", got)
	}
	if got := logRead("device-abc", "../../etc/passwd", "debug", 0); got != nil {
		t.Errorf("a day that is not a date was read: %v", got)
	}

	// Ninety-one days later the first day's files are deleted; ninety days later they are not.
	day = day.AddDate(0, 0, 90)
	logf("error", "ninety days on")
	if _, err := os.Stat(file); err != nil {
		t.Error("a file exactly ninety days old was deleted")
	}
	day = day.AddDate(0, 0, 1)
	logf("error", "ninety-one days on")
	if _, err := os.Stat(file); err == nil {
		t.Error("the portal's file older than ninety days was kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "device-abc-2026-03-01.log")); err == nil {
		t.Error("the device's file older than ninety days was kept")
	}
	if got := logDaysOf("portal"); len(got) != 2 || got[0] != "2026-05-31" || got[1] != "2026-05-30" {
		t.Errorf("the days kept are %v", got)
	}
	// Shortening the time deletes at once.
	logSetDays(1)
	if got := logDaysOf("portal"); len(got) != 2 {
		t.Errorf("one day back was not kept: %v", got)
	}
	day = day.AddDate(0, 0, 1)
	logSetDays(2)
	logSetDays(1)
	if got := logDaysOf("portal"); len(got) != 1 || got[0] != "2026-05-31" {
		t.Errorf("after shortening, the days kept are %v", got)
	}
}

func TestLogSinceSendsEachLineOnce(t *testing.T) {
	defer logReset()
	_, start := logSince(0)
	logf("debug", "first")
	logf("info", "second")
	lines, newest := logSince(start)
	if len(lines) != 2 || !strings.Contains(lines[0], "first") || !strings.Contains(lines[1], "second") {
		t.Fatalf("logSince gave %v", lines)
	}
	logf("warn", "third")
	lines, _ = logSince(newest)
	if len(lines) != 1 || !strings.Contains(lines[0], "third") {
		t.Errorf("the second batch is %v", lines)
	}
}

func TestLogsAndSettingsAreForAdmins(t *testing.T) {
	for _, path := range []string{"/logs", "/logs.txt", "/settings"} {
		if got := needs(httptest.NewRequest("GET", path, nil)); got != "admin" {
			t.Errorf("GET %s needs %q", path, got)
		}
	}
	for _, path := range []string{"/settings", "/settings/reset"} {
		if got := needs(httptest.NewRequest("POST", path, nil)); got != "admin" {
			t.Errorf("POST %s needs %q", path, got)
		}
	}
}

func TestSettings(t *testing.T) {
	defer logReset()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := p.Cfg()
	if c.LogDays != 90 || c.SessionHours != 12 || c.RememberDays != 30 || c.SignInFailures != 10 || c.EnrolHours != 24 || c.RunningHours != 6 || c.JobHistoryDays != 90 || c.AgentScanMinutes != 0 || c.LogLevel != "" {
		t.Errorf("the defaults are %+v", c)
	}

	// One bad value stops everything, and each bad value is named.
	bad, err := p.ChangeSettings("alex", map[string]string{"log_days": "30", "session_hours": "0", "log_level": "loud", "agent_scan_minutes": "3", "sign_in_failures": "ten"})
	if err != nil || len(bad) != 4 || bad["session_hours"] == "" || bad["log_level"] == "" || bad["agent_scan_minutes"] == "" || bad["sign_in_failures"] == "" {
		t.Errorf("bad values gave %v, %v", bad, err)
	}
	if p.Cfg().LogDays != 90 {
		t.Error("a good value was saved alongside bad ones")
	}

	bad, err = p.ChangeSettings("alex", map[string]string{"log_days": "30", "agent_log_level": "debug", "agent_scan_minutes": "15", "session_hours": " 8 "})
	if err != nil || len(bad) != 0 {
		t.Fatalf("good values gave %v, %v", bad, err)
	}
	c = p.Cfg()
	if c.LogDays != 30 || c.AgentLogLevel != "debug" || c.AgentScanMinutes != 15 || c.SessionHours != 8 || c.EnrolHours != 24 {
		t.Errorf("after the change the settings are %+v", c)
	}
	_, _, _, _, events := p.snapshot()
	said := ""
	for _, e := range events {
		said += e.Who + ": " + e.What + "\n"
	}
	for _, want := range []string{`alex: Changed the setting "Keep logs for" from 90 days to 30 days`, `from what each was started with to debug`, `from as each agent was started to 15 minutes`} {
		if !strings.Contains(said, want) {
			t.Errorf("the activity record lacks %q in:\n%s", want, said)
		}
	}

	// They survive a restart, and a value equal to its default is not stored.
	q, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := q.Cfg(); c.LogDays != 30 || c.AgentScanMinutes != 15 || c.SessionHours != 8 {
		t.Errorf("after a restart the settings are %+v", c)
	}
	if q.Settings.EnrolHours != 0 {
		t.Errorf("a default was stored as %d", q.Settings.EnrolHours)
	}

	// Zero is allowed where it has a meaning, and nowhere else.
	if bad, _ := q.ChangeSettings("alex", map[string]string{"agent_scan_minutes": "0"}); len(bad) != 0 || q.Cfg().AgentScanMinutes != 0 {
		t.Errorf("zero minutes gave %v", bad)
	}
	if bad, _ := q.ChangeSettings("alex", map[string]string{"log_days": "0"}); len(bad) != 1 {
		t.Error("keeping logs for zero days was accepted")
	}

	if err := q.ResetSettings("alex"); err != nil {
		t.Fatal(err)
	}
	if c := q.Cfg(); c.LogDays != 90 || c.SessionHours != 12 || c.AgentLogLevel != "" {
		t.Errorf("after a reset the settings are %+v", c)
	}
}

func TestActivityFollowsLogRetention(t *testing.T) {
	defer logReset()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old, _ := time.Parse(time.RFC3339, now.AddDate(0, 0, -100).Format(time.RFC3339))
	body := `{"at":"` + old.Format(time.RFC3339) + `","who":"alex","what":"long ago"}` + "\n" +
		`{"at":"` + now.Format(time.RFC3339) + `","who":"alex","what":"just now"}` + "\n"
	os.WriteFile(filepath.Join(dir, "activity.jsonl"), []byte(body), 0o600)
	p.mu.Lock()
	p.pruneActivity(now)
	p.mu.Unlock()
	b, _ := os.ReadFile(filepath.Join(dir, "activity.jsonl"))
	if strings.Contains(string(b), "long ago") || !strings.Contains(string(b), "just now") {
		t.Errorf("after pruning the record holds %q", b)
	}
}
