// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"
	"time"
)

// The cleaning-up rules do nothing until they are set, nothing at the moment
// they are saved, say beforehand what they would take, and in the daily pass
// take exactly that and write it down.
func TestTheCleaningUpRulesTakeWhatTheySayAndNothingElse(t *testing.T) {
	defer logReset()
	s := newSite(t)
	now := time.Now()
	enrol := func(name string, heard time.Duration, revoked bool) string {
		t.Helper()
		tok, _ := s.p.NewEnrolToken()
		id, _, err := s.p.Enrol(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		s.p.mu.Lock()
		d := s.p.devices[id]
		d.Enrolled, d.LastSeen, d.Revoked = now.Add(-400*24*time.Hour), now.Add(-heard), revoked
		s.p.saveDevice(d)
		s.p.done()
		return id
	}
	day := 24 * time.Hour
	silent := enrol("silent-01", 40*day, false)
	recent := enrol("recent-02", 10*day, false)
	ended := enrol("ended-03", 300*day, true)
	// Jobs: one that ran once long ago, one that ran once lately, one long
	// ago with a run still open, a recurring one and a policy, both old. Long
	// ago is eighty days: less than the ninety that runs are kept for anyway.
	job := func(id, when string, policy bool, ran time.Duration, state string) {
		s.p.mu.Lock()
		j := &Job{ID: id, Title: "job " + id, When: when, Policy: policy, Created: now.Add(-ran), LastRun: now.Add(-ran), Runs: 1, Reboot: "never"}
		s.p.jobs[id] = j
		s.p.put("jobs", id, j)
		task := &Task{ID: "t" + id, JobID: id, JobTitle: j.Title, DeviceID: recent, Created: now.Add(-ran), NotAfter: now.Add(24 * time.Hour), State: state}
		s.p.tasks[task.ID] = task
		s.p.put("tasks", task.ID, task)
		s.p.done()
	}
	job("aaaa01", "now", false, 80*day, "done")
	job("aaaa02", "now", false, 5*day, "done")
	job("aaaa03", "once", false, 80*day, "queued")
	job("aaaa04", "recurring", false, 80*day, "done")
	job("aaaa05", "now", true, 80*day, "done")
	pass := func() {
		s.p.mu.Lock()
		s.p.pruned = ""
		s.p.mu.Unlock()
		s.p.tick(time.Now())
	}
	state := func() (revoked []string, jobs, tasks int) {
		s.p.mu.Lock()
		defer s.p.mu.Unlock()
		for _, id := range []string{silent, recent, ended} {
			if s.p.devices[id].Revoked {
				revoked = append(revoked, s.p.devices[id].Name)
			}
		}
		for _, id := range []string{"aaaa01", "aaaa02", "aaaa03", "aaaa04", "aaaa05"} {
			if s.p.jobs[id] != nil {
				jobs++
			}
			if s.p.tasks["t"+id] != nil {
				tasks++
			}
		}
		return
	}

	// Nothing is set: a pass takes nothing, and the page says nothing.
	pass()
	if revoked, jobs, tasks := state(); len(revoked) != 1 || jobs != 5 || tasks != 5 || s.p.PurgePreview() != "" {
		t.Fatalf("with no rule set: access ended for %v, %d jobs, %d runs, and the page says %q", revoked, jobs, tasks, s.p.PurgePreview())
	}
	// What is not a number of days in range is refused.
	if bad, _ := s.p.ChangeSettings("administrator", map[string]string{"silent_end_days": "3", "one_time_job_days": "99999"}); len(bad) != 2 {
		t.Errorf("three days and 99999 days were not both refused: %v", bad)
	}
	// Saved: nothing is taken yet, and the page says what would be.
	if bad, err := s.p.ChangeSettings("administrator", map[string]string{"silent_end_days": "30", "one_time_job_days": "30"}); err != nil || len(bad) != 0 {
		t.Fatalf("saving the rules: %v %v", bad, err)
	}
	if revoked, jobs, _ := state(); len(revoked) != 1 || jobs != 5 {
		t.Fatalf("the rules acted the moment they were saved: access ended for %v, %d jobs", revoked, jobs)
	}
	said := s.p.PurgePreview()
	if !strings.Contains(said, "it would end the access of 1 device (silent-01)") || !strings.Contains(said, "it would remove 1 finished job and 1 run of theirs") || !strings.Contains(said, "never at the moment they are saved") {
		t.Errorf("what the page says the rules would do: %q", said)
	}
	admin := s.signIn(map[string][]string{"with": {"token"}, "token": {s.adminToken}})
	if _, page := admin.get("/settings"); !strings.Contains(page, "Cleaning up") || !strings.Contains(page, "it would end the access of 1 device (silent-01)") {
		t.Error("the Settings page does not say what the rules would do")
	}

	// The pass takes exactly that.
	pass()
	revoked, jobs, tasks := state()
	if strings.Join(revoked, " ") != "silent-01 ended-03" || jobs != 4 || tasks != 4 {
		t.Fatalf("after the pass: access ended for %v, %d jobs and %d runs left", revoked, jobs, tasks)
	}
	s.p.mu.Lock()
	gone, kept := s.p.jobs["aaaa01"] == nil && s.p.tasks["taaaa01"] == nil, s.p.jobs["aaaa03"] != nil && s.p.jobs["aaaa04"] != nil && s.p.jobs["aaaa05"] != nil && s.p.jobs["aaaa02"] != nil
	s.p.mu.Unlock()
	if !gone || !kept {
		t.Errorf("the job that ran once long ago is gone: %v; the recent one, the one with a run open, the recurring one and the policy are kept: %v", gone, kept)
	}
	_, record := admin.get("/activity?q=the+settings+page+says+to")
	if !strings.Contains(record, "Ended access for device silent-01, which had not been heard from for 40 days: the Settings page says to after 30") ||
		!strings.Contains(record, "Removed 1 job that ran once and finished more than 30 days ago, with 1 run: the Settings page says to") {
		t.Errorf("the activity record does not say what the rules took: %s", clip(record, 2000))
	}
	// The device is still there, marked, with nothing lost.
	if _, page := admin.get("/devices/" + silent); !strings.Contains(page, "silent-01") {
		t.Error("the device whose access was ended is gone")
	}
	// A second pass takes nothing more, and the page says so.
	pass()
	if revoked, jobs, _ := state(); len(revoked) != 2 || jobs != 4 {
		t.Errorf("a second pass took more: %v, %d jobs", revoked, jobs)
	}
	if said := s.p.PurgePreview(); !strings.Contains(said, "it would end the access of 0 devices") || !strings.Contains(said, "it would remove 0 finished jobs") {
		t.Errorf("after the pass the page says: %q", said)
	}
	// Set back to never, the rules are off again.
	if bad, err := s.p.ChangeSettings("administrator", map[string]string{"silent_end_days": "0", "one_time_job_days": "0"}); err != nil || len(bad) != 0 || s.p.PurgePreview() != "" {
		t.Errorf("setting the rules back to never: %v %v %q", bad, err, s.p.PurgePreview())
	}
}
