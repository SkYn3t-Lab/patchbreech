// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

func TestSettings(t *testing.T) {
	defer logs.Reset()
	dir := t.TempDir()
	p, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := p.Cfg()
	if c.LogDays != 30 || c.SessionHours != 12 || c.RememberDays != 30 || c.SignInFailures != 10 || c.EnrollHours != 24 || c.RunningHours != 6 || c.JobHistoryDays != 90 || c.AgentScanMinutes != 0 || c.LogLevel != "" {
		t.Errorf("the defaults are %+v", c)
	}

	// One bad value stops everything, and each bad value is named.
	bad, err := p.ChangeSettings("alex", map[string]string{"log_days": "14", "session_hours": "0", "log_level": "loud", "agent_scan_minutes": "3", "sign_in_failures": "ten"})
	if err != nil || len(bad) != 4 || bad["session_hours"] == "" || bad["log_level"] == "" || bad["agent_scan_minutes"] == "" || bad["sign_in_failures"] == "" {
		t.Errorf("bad values gave %v, %v", bad, err)
	}
	if p.Cfg().LogDays != 30 {
		t.Error("a good value was saved alongside bad ones")
	}

	bad, err = p.ChangeSettings("alex", map[string]string{"log_days": "14", "agent_log_level": "debug", "agent_scan_minutes": "15", "session_hours": " 8 "})
	if err != nil || len(bad) != 0 {
		t.Fatalf("good values gave %v, %v", bad, err)
	}
	c = p.Cfg()
	if c.LogDays != 14 || c.AgentLogLevel != "debug" || c.AgentScanMinutes != 15 || c.SessionHours != 8 || c.EnrollHours != 24 {
		t.Errorf("after the change the settings are %+v", c)
	}
	_, _, _, _, events := p.snapshot()
	said := ""
	for _, e := range events {
		said += e.Who + ": " + e.What + "\n"
	}
	for _, want := range []string{`alex: Changed the setting "Keep logs for" from 30 days to 14 days`, `from what each was started with to debug`, `from as each agent was started to 15 minutes`} {
		if !strings.Contains(said, want) {
			t.Errorf("the activity record lacks %q in:\n%s", want, said)
		}
	}

	// They survive a restart, and a value equal to its default is not stored.
	q, err := OpenPortal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := q.Cfg(); c.LogDays != 14 || c.AgentScanMinutes != 15 || c.SessionHours != 8 {
		t.Errorf("after a restart the settings are %+v", c)
	}
	if q.Settings.EnrollHours != 0 {
		t.Errorf("a default was stored as %d", q.Settings.EnrollHours)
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
	if c := q.Cfg(); c.LogDays != 30 || c.SessionHours != 12 || c.AgentLogLevel != "" {
		t.Errorf("after a reset the settings are %+v", c)
	}
}

func TestActivityFollowsLogRetention(t *testing.T) {
	defer logs.Reset()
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
