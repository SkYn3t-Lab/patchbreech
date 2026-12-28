// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// how says how many runs a job has started and whether it waits.
func (s *site) how(id string) (runs int, waits bool) {
	jobs, tasks, _, _, _ := s.p.snapshot()
	for _, t := range tasks {
		if t.JobID == id {
			runs++
		}
	}
	for _, j := range jobs {
		if j.ID == id {
			waits = !j.Awaiting.IsZero()
		}
	}
	return runs, waits
}

// A job on as many devices as the setting says waits for somebody who had
// no part in it: not who made it, not who asked for the run.
func TestALargeJobWaitsForASecondPerson(t *testing.T) {
	s := newSite(t)
	ann, bob := s.account("ann", "operator"), s.account("bob", "operator")
	both := func(title string) *Job {
		return &Job{Title: title, Devices: []string{s.device, s.other}, When: "now", Reboot: "always", Enabled: true, Select: model.Selection{Mode: "none"}}
	}
	want := func(what, id string, runs int, waits bool) {
		t.Helper()
		if r, w := s.how(id); r != runs || w != waits {
			t.Errorf("%s: %d runs, waiting %v; want %d, %v", what, r, w, runs, waits)
		}
	}
	made := func(who string, j *Job) string {
		t.Helper()
		if err := s.p.SaveJob(who, j); err != nil {
			t.Fatal(err)
		}
		return j.ID
	}
	want("with no such setting a job starts at once", made("ann", both("before")), 2, false)

	s.set("approve_from", "2")
	one := both("one device")
	one.Devices = one.Devices[:1]
	want("a job on fewer devices starts at once", made("ann", one), 1, false)

	id := made("ann", both("two devices"))
	want("a job on as many waits", id, 0, true)
	if code, page := ann.get("/jobs/" + id); code != 200 || !strings.Contains(page, "waits for approval by a second person") || !strings.Contains(page, `id="secondperson"`) || strings.Contains(page, "Approve and run") {
		t.Errorf("the page of who made it: %d", code)
	}
	if code, _ := ann.post("/jobs/"+id+"/approve", nil); code == http.StatusSeeOther {
		t.Error("who made it approved it")
	}
	if code, _ := ann.post("/jobs/"+id+"/run", nil); code != http.StatusSeeOther {
		t.Errorf("who made it asks for it again: %d", code)
	}
	want("who made it can neither approve nor start it", id, 0, true)
	if code, page := bob.get("/jobs"); code != 200 || !strings.Contains(page, "waits for approval</span>") {
		t.Errorf("the list of jobs says that it waits: %d", code)
	}
	if code, page := bob.get("/jobs/" + id); code != 200 || !strings.Contains(page, "Approve and run") || !strings.Contains(page, "(ann)") {
		t.Errorf("the page of a second person: %d", code)
	}
	if code, _ := bob.post("/jobs/"+id+"/approve", nil); code != http.StatusSeeOther {
		t.Errorf("a second person approves it: %d", code)
	}
	want("approved", id, 2, false)

	// One made it and another starts it: two people had a hand in it.
	id = made("ann", both("made by one"))
	if _, err := s.p.JobAction("bob", id, "skip"); err != nil {
		t.Fatal(err)
	}
	want("skipped", id, 0, false)
	if _, err := s.p.JobAction("bob", id, "run"); err != nil {
		t.Fatal(err)
	}
	want("started by another", id, 2, false)

	// The program of an account is that account.
	ask := s.asker(s.key("ann", KeyScope{Grants: map[string]string{areaJobs: levelWrite, areaRestart: levelWrite}, Devices: devicesAll}))
	id = made("ann", both("by a key"))
	if code, said := ask("POST", "/api/v2/jobs/"+id+"/approve", "", nil); code != 400 || !strings.Contains(said, "second person") {
		t.Errorf("a key of who made it: %d %s", code, said)
	}
	want("a key of who made it", id, 0, true)
	if code, said := ask("POST", "/api/v2/jobs", `{"title": "asked for by a program", "devices": ["`+s.device+`", "`+s.other+`"], "updates": "none", "restart": "always"}`, nil); code != 201 || !strings.Contains(said, "second person") {
		t.Errorf("the answer to a job that waits: %d %s", code, said)
	}
}

// The yes to a job on a schedule stands until the job, or a script it runs,
// is another one.
func TestAnApprovalStandsUntilTheJobChanges(t *testing.T) {
	s := newSite(t)
	s.set("approve_from", "1")
	j := &Job{Title: "Weekly", Devices: []string{s.device}, When: "recurring", Cron: "0 3 * * *", Reboot: "never", Enabled: true,
		Select: model.Selection{Mode: "none"}, Post: []model.Action{{Kind: "script", Script: s.script}}}
	if err := s.p.SaveJob("ann", j); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	due := func(what string, waits bool) {
		t.Helper()
		before, _ := s.how(j.ID)
		s.p.mu.Lock()
		s.p.jobs[j.ID].LastRun = now.Add(-48 * time.Hour)
		s.p.mu.Unlock()
		s.p.tick(now)
		if runs, w := s.how(j.ID); w != waits || (runs > before) == waits {
			t.Errorf("%s: %d runs after %d, waiting %v", what, runs, before, w)
		}
	}
	act := func(who, action string, fails bool) {
		t.Helper()
		if _, err := s.p.JobAction(who, j.ID, action); (err != nil) != fails {
			t.Errorf("%s by %s: %v", action, who, err)
		}
	}
	due("the first time", true)
	act("ann", "approve", true)
	act("bob", "approve", false)
	due("approved once", false)

	// A name alone changes nothing.
	c := *j
	c.Title = "Every week"
	if err := s.p.ChangeJob("ann", j.ID, &c); err != nil {
		t.Fatal(err)
	}
	due("another title", false)

	c = *s.p.jobs[j.ID]
	c.Reboot = "always"
	if err := s.p.ChangeJob("bob", j.ID, &c); err != nil {
		t.Fatal(err)
	}
	due("changed", true)
	act("bob", "approve", true)
	act("ann", "approve", false)
	due("approved again", false)

	if _, err := s.p.SaveScript("cat", s.script, "tidy up", "sh", "true"); err != nil {
		t.Fatal(err)
	}
	due("a script by another name", false)
	if _, err := s.p.SaveScript("cat", s.script, "tidy up", "sh", "rm -rf /var/tmp/cache"); err != nil {
		t.Fatal(err)
	}
	due("a script that does something else", true)
	act("cat", "approve", true)
	act("ann", "approve", false)

	// A run nobody approves in time does not happen, and one that was to
	// run once is over.
	once := &Job{Title: "Once", Devices: []string{s.device}, When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}}
	if err := s.p.SaveJob("ann", once); err != nil {
		t.Fatal(err)
	}
	s.p.tick(now.Add(25 * time.Hour))
	s.p.tick(now.Add(26 * time.Hour))
	if runs, waits := s.how(once.ID); runs != 0 || waits || s.p.jobs[once.ID].Enabled {
		t.Errorf("not approved in time: %d runs, waiting %v, enabled %v", runs, waits, s.p.jobs[once.ID].Enabled)
	}
}
