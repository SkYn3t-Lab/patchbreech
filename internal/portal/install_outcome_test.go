// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// A job's page says in plain words what unconfirmed means and what to do,
// under the update it is said of and under no other, so that nobody has to
// learn the word.
func TestTheJobsPageSaysWhatUnconfirmedMeans(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	now := time.Now()
	tok, _ := s.p.NewEnrollToken()
	id, _, err := s.p.Enroll(tok, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	s.p.mu.Lock()
	j := &Job{ID: "cccc01", Title: "Updates for web-01", When: "now", Created: now, LastRun: now, Runs: 1, Reboot: "never", Select: model.Selection{Mode: "all"}}
	s.p.jobs[j.ID] = j
	s.p.put("jobs", j.ID, j)
	task := &model.Task{ID: "tc0001", JobID: j.ID, JobTitle: j.Title, DeviceID: id, Created: now, NotAfter: now.Add(time.Hour), State: "failed", Finished: now,
		Results: []model.StepResult{{Kind: "apply", Name: "Install updates", Status: "failed", Items: []model.ItemResult{
			{Provider: "apt", Name: "curl", From: "1", To: "2", Status: updates.Unconfirmed, Detail: "This update is no longer listed, and that does not show it is installed. The install said: exit status 100"},
			{Provider: "apt", Name: "vim", From: "1", To: "2", Status: "installed"},
		}}}}
	s.p.tasks[task.ID] = task
	s.p.put("tasks", task.ID, task)
	s.p.done()

	_, page := s.account("the-admin", "admin").get("/jobs/cccc01")
	const plain = "Unconfirmed means nothing could tell whether this update is installed. Look on the machine. A check will list the update again if it is still needed."
	if strings.Count(page, plain) != 1 {
		t.Errorf("the page says what unconfirmed means %d time(s), want once", strings.Count(page, plain))
	}
	for _, want := range []string{`<span class="label warn">unconfirmed</span>`, "The install said: exit status 100", `<span class="label ok">installed</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// A portal counts an unconfirmed update by itself: not among the installed
// and not among the failed.
func TestThePortalCountsAnUnconfirmedUpdateByItself(t *testing.T) {
	p, id, secret := numbersPortal(t)
	today := numberDay(time.Now())
	curl := model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2"}
	if err := p.Accept(id, secret, &model.Report{Hostname: "web-01", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: []model.Update{curl}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveJob("ann", &Job{Title: "All", Devices: []string{id}, Select: model.Selection{Mode: "all"}, When: "now", Reboot: "never", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	taken, err := p.Poll(id, secret, model.Caps{Root: true})
	if err != nil || len(taken) != 1 {
		t.Fatalf("no run was handed out: %v", err)
	}
	results := []model.StepResult{{Kind: "update", Status: "failed", Items: []model.ItemResult{
		{Provider: "apt", Name: "curl", From: "1", To: "2", Status: updates.Unconfirmed, Detail: "This update is no longer listed."},
		{Provider: "apt", Name: "vim", From: "1", To: "2", Status: "installed"},
	}}}
	if err := p.Finish(id, secret, taken[0].ID, "failed", results); err != nil {
		t.Fatal(err)
	}
	got := fleetNumbers(t, p, today)
	wantNumbers(t, got, map[string]int64{"runs:failed": 1, "installed": 1, "install_unconfirmed": 1})
	var names []string
	for name := range got {
		names = append(names, name)
	}
	sort.Strings(names)
	if got["install_failed"] != 0 {
		t.Errorf("an unconfirmed update was counted as failed: %v", names)
	}
}
