// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestSelectionLeavesAndWire(t *testing.T) {
	curl := model.Update{Provider: "apt", Name: "curl", Current: "8.5.0-1", Target: "8.5.0-2"}
	pg := model.Update{Provider: "apt", Name: "postgresql-16", Current: "16.4", Target: "16.8"}
	kernel := model.Update{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-60", Target: "6.8.0-61"}

	s := model.Selection{Mode: "all", Exclude: []string{"Postgresql*"}, Young: []string{"apt|curl"}}
	if why := s.Leaves(pg); !strings.Contains(why, "Never installed") {
		t.Errorf("an excluded update is left because %q", why)
	}
	if why := s.Leaves(curl); !strings.Contains(why, "Not yet") {
		t.Errorf("a young update is left because %q", why)
	}
	if why := s.Leaves(kernel); why != "" {
		t.Errorf("a kernel is left by a selection that does not narrow: %q", why)
	}
	if why := (model.Selection{Mode: "all", Only: "routine"}).Leaves(kernel); !strings.Contains(why, "kernel") {
		t.Errorf("a kernel is left by a routine-only selection because %q", why)
	}
	chosen, _, skipped := s.Pick([]model.Update{curl, pg, kernel})
	if strings.Join(names(chosen), " ") != "linux-image-generic" || strings.Join(names(skipped), " ") != "curl postgresql-16" {
		t.Errorf("picked %v, skipped %v", names(chosen), names(skipped))
	}

	// Anything that narrows makes the mode one an old agent does not know.
	for _, c := range []struct {
		s    model.Selection
		mode string
	}{
		{model.Selection{Mode: "all"}, "all"},
		{model.Selection{Mode: "security", Only: "routine"}, "security+routine"},
		{model.Selection{Mode: "all", Exclude: []string{"x*"}}, "all+"},
		{model.Selection{Mode: "all", Young: []string{"apt|curl"}}, "all+"},
	} {
		w := c.s.Wire()
		if w.Mode != c.mode || w.Only != "" {
			t.Errorf("%+v goes out as mode %q only %q, want %q", c.s, w.Mode, w.Only, c.mode)
		}
		// And what goes out picks the same as what was meant.
		a, _, _ := c.s.Pick([]model.Update{curl, pg, kernel})
		b, _, _ := w.Pick([]model.Update{curl, pg, kernel})
		if strings.Join(names(a), " ") != strings.Join(names(b), " ") {
			t.Errorf("%+v picks %v but goes out picking %v", c.s, names(a), names(b))
		}
	}
}

func TestDeviceRemembersWhenAnUpdateFirstAppeared(t *testing.T) {
	day := 24 * time.Hour
	start := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	d := &Device{Report: &model.Report{Updates: []model.Update{{Provider: "apt", Name: "curl", Target: "2"}, {Provider: "apt", Name: "held", Blocked: "kept back"}}}}
	d.remember(start)
	d.Report.Updates = append(d.Report.Updates, model.Update{Provider: "apt", Name: "tzdata", Target: "2025b"})
	d.remember(start.Add(2 * day))
	if got := d.young(3, start.Add(2*day)); strings.Join(got, " ") != "apt|curl apt|tzdata" {
		t.Errorf("after two days, young is %v", got)
	}
	if got := d.young(3, start.Add(4*day)); strings.Join(got, " ") != "apt|tzdata" {
		t.Errorf("after four days, young is %v", got)
	}
	if got := d.young(0, start); got != nil {
		t.Errorf("a policy that does not wait finds young: %v", got)
	}
	// A newer version starts the wait again, and what is gone is forgotten.
	d.Report.Updates = []model.Update{{Provider: "apt", Name: "curl", Target: "3"}}
	d.remember(start.Add(10 * day))
	if got := d.young(3, start.Add(10*day)); strings.Join(got, " ") != "apt|curl" || len(d.Seen) != 1 {
		t.Errorf("after a newer version, young is %v and %d are remembered", got, len(d.Seen))
	}
}

func TestPolicyLifecycle(t *testing.T) {
	defer logs.Reset()
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p.mu.Lock()
	d := &Device{ID: "aaaaaaaaaaaa", Name: "web-01", Enrolled: now, LastSeen: now, Report: &model.Report{Hostname: "web-01", OS: "linux", Providers: []string{"apt"}, Updates: []model.Update{
		{Provider: "apt", Name: "curl", Current: "8.5.0-1", Target: "8.5.0-2", Security: true},
		{Provider: "apt", Name: "openssl", Current: "3.0.13-1", Target: "3.0.13-2", Security: true},
		{Provider: "apt", Name: "postgresql-16", Current: "16.4", Target: "16.8", Security: true},
		{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-60", Target: "6.8.0-61", Security: true},
	}}}
	d.remember(now.Add(-10 * 24 * time.Hour))
	d.Report.Updates = append(d.Report.Updates, model.Update{Provider: "apt", Name: "tzdata", Current: "2025a", Target: "2025b", Security: true})
	d.remember(now)
	p.devices[d.ID] = d
	p.mu.Unlock()

	bad := &Job{Title: "Nightly", Devices: []string{d.ID}, Policy: true, When: "now", Select: model.Selection{Mode: "security"}, Reboot: "never", Enabled: true}
	if err := p.SaveJob("alex", bad); err == nil {
		t.Error("a policy without a schedule was saved")
	}
	j := &Job{Title: "Nightly", Devices: []string{d.ID}, Policy: true, When: "recurring", Cron: "0 3 * * *", MinAgeDays: 3, Approve: true,
		Select: model.Selection{Mode: "security", Only: "routine", Exclude: []string{"openssl"}}, Reboot: "never", Enabled: true}
	if err := p.SaveJob("alex", j); err != nil {
		t.Fatal(err)
	}

	// If it ran now: curl only. openssl is excluded, tzdata too new, the
	// database and the kernel not routine.
	rows := p.preview(j, now)
	if len(rows) != 1 || strings.Join(names(rows[0].Install), " ") != "curl" || len(rows[0].Left) != 4 {
		t.Fatalf("the preview is %+v", rows)
	}

	// When it is due it asks instead of running.
	p.mu.Lock()
	j = p.jobs[j.ID]
	j.LastRun = now.Add(-48 * time.Hour)
	p.mu.Unlock()
	p.tick(now)
	_, tasks, _, _, _ := p.snapshot()
	p.mu.Lock()
	waiting := !p.jobs[j.ID].Awaiting.IsZero()
	p.mu.Unlock()
	if len(tasks) != 0 || !waiting {
		t.Fatalf("a policy that asks first started %d runs, waiting %v", len(tasks), waiting)
	}
	if _, err := p.JobAction("alex", j.ID, "approve"); err != nil {
		t.Fatal(err)
	}
	_, tasks, _, _, _ = p.snapshot()
	if len(tasks) != 1 {
		t.Fatalf("after approval there are %d runs", len(tasks))
	}
	// The device is told what to leave, in a mode an old agent refuses.
	var sel *model.Selection
	for _, s := range tasks[0].Steps {
		if s.Kind == "apply" {
			sel = s.Select
		}
	}
	if sel == nil || sel.Mode != "security+routine" || strings.Join(sel.Young, " ") != "apt|tzdata" || strings.Join(sel.Exclude, " ") != "openssl" {
		t.Fatalf("the device is sent %+v", sel)
	}
	chosen, _, _ := sel.Pick(d.Report.Updates)
	if strings.Join(names(chosen), " ") != "curl" {
		t.Errorf("the agent would install %v", names(chosen))
	}
	if _, err := p.JobAction("alex", j.ID, "approve"); err == nil {
		t.Error("a policy that is not waiting was approved")
	}

	// A request nobody answers within the window is withdrawn.
	p.mu.Lock()
	p.jobs[j.ID].Awaiting = now.Add(-25 * time.Hour)
	p.jobs[j.ID].LastRun = now
	p.mu.Unlock()
	p.tick(now)
	p.mu.Lock()
	waiting = !p.jobs[j.ID].Awaiting.IsZero()
	p.mu.Unlock()
	if waiting {
		t.Error("a request for approval older than the window is still waiting")
	}

	// An ordinary job does not keep a policy's settings.
	plain := &Job{Title: "Once", Devices: []string{d.ID}, When: "now", MinAgeDays: 5, Approve: true, Select: model.Selection{Mode: "all", Exclude: []string{"x"}}, Reboot: "never", Enabled: true}
	if err := p.SaveJob("alex", plain); err != nil {
		t.Fatal(err)
	}
	if plain.MinAgeDays != 0 || plain.Approve || plain.Select.Exclude != nil {
		t.Errorf("an ordinary job kept %+v", plain)
	}
}
