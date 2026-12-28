// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The cleaning-up rules do nothing until they are set, nothing at the moment
// they are saved, say beforehand what they would take, and in the daily pass
// take exactly that and write it down.
func TestTheCleaningUpRulesTakeWhatTheySayAndNothingElse(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	now := time.Now()
	enroll := func(name string, heard time.Duration, revoked bool) string {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, _, err := s.p.Enroll(tok, name)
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
	silent := enroll("silent-01", 40*day, false)
	recent := enroll("recent-02", 10*day, false)
	ended := enroll("ended-03", 300*day, true)
	// Jobs: one that ran once long ago, one that ran once lately, one long
	// ago with a run still open, a recurring one and a policy, both old. Long
	// ago is eighty days: less than the ninety that runs are kept for anyway.
	job := func(id, when string, policy bool, ran time.Duration, state string) {
		s.p.mu.Lock()
		j := &Job{ID: id, Title: "job " + id, When: when, Policy: policy, Created: now.Add(-ran), LastRun: now.Add(-ran), Runs: 1, Reboot: "never"}
		s.p.jobs[id] = j
		s.p.put("jobs", id, j)
		task := &model.Task{ID: "t" + id, JobID: id, JobTitle: j.Title, DeviceID: recent, Created: now.Add(-ran), NotAfter: now.Add(24 * time.Hour), State: state}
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

	// This is about the two rules that do nothing until they are set. The
	// third, which is in force from the start, has a test of its own and is
	// switched off here.
	if bad, err := s.p.ChangeSettings("administrator", map[string]string{"ended_remove_days": "0"}); err != nil || len(bad) != 0 {
		t.Fatalf("switching the third rule off: %v %v", bad, err)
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
		t.Errorf("the activity record does not say what the rules took: %s", text.Clip(record, 2000))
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

// A device is removed altogether thirty days after its access was ended,
// unless the rule was changed or switched off: with its runs and with the
// devices it looked after, and with a line in the activity record for each.
// A device ended before the day was kept counts from the first pass.
func TestADeviceIsRemovedSomeDaysAfterItsAccessWasEnded(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	now := time.Now()
	day := 24 * time.Hour
	enroll := func(name string) string {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, _, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// ended is set as having had its access ended that long ago; zero
	// leaves the day unknown, as an earlier version left it.
	end := func(id string, ago time.Duration) {
		s.p.mu.Lock()
		d := s.p.devices[id]
		d.Revoked = true
		if ago > 0 {
			d.Ended = now.Add(-ago)
		}
		s.p.saveDevice(d)
		s.p.done()
	}
	pass := func() {
		s.p.mu.Lock()
		s.p.pruned = ""
		s.p.mu.Unlock()
		s.p.tick(time.Now())
	}
	have := func(ids ...string) (n int) {
		s.p.mu.Lock()
		defer s.p.mu.Unlock()
		for _, id := range ids {
			if s.p.devices[id] != nil {
				n++
			}
		}
		return
	}
	if got := s.p.Cfg().EndedRemoveDays; got != 30 {
		t.Fatalf("the rule starts at %d days, not 30", got)
	}

	long := enroll("long-gone")  // ended 40 days ago: goes
	lately := enroll("lately")   // ended 10 days ago: stays
	live := enroll("live")       // not ended: stays
	unknown := enroll("unknown") // ended, nobody knows when: counts from now
	// long-gone looked after two devices and has two runs; live has one.
	s.p.mu.Lock()
	for _, name := range []string{"child-b", "child-a"} {
		c := &Device{ID: hostos.HashOf(long + "/" + name)[:12], Name: name, Parent: long, Enrolled: now.Add(-100 * day)}
		s.p.devices[c.ID] = c
		s.p.saveDevice(c)
	}
	childA, childB := hostos.HashOf(long + "/child-a")[:12], hostos.HashOf(long + "/child-b")[:12]
	for id, device := range map[string]string{"run1": long, "run2": long, "run3": live, "run4": childA} {
		task := &model.Task{ID: id, JobID: "aaaa01", JobTitle: "a job", DeviceID: device, Created: now, NotAfter: now.Add(day), State: "done"}
		s.p.tasks[id] = task
		s.p.put("tasks", id, task)
	}
	s.p.done()
	end(long, 40*day)
	end(lately, 10*day)
	end(unknown, 0)

	// The API says when access was ended, for the one whose day is known.
	api := func(id string) string {
		s.p.mu.Lock()
		d := *s.p.devices[id]
		s.p.mu.Unlock()
		if at := apiDeviceOf(d, false, false, false).AccessEndedAt; at != nil {
			return at.Format(time.RFC3339)
		}
		return ""
	}
	if got, want := api(lately), now.Add(-10*day).Format(time.RFC3339); got != want || api(live) != "" || api(unknown) != "" {
		t.Errorf("the API gives the day access was ended as %q (want %q), %q for a live device and %q for an unknown day", got, want, api(live), api(unknown))
	}

	// Before the pass the page says what would go, and nothing has.
	said := s.p.PurgePreview()
	if !strings.Contains(said, "it would remove 3 devices altogether (child-a, child-b, long-gone)") {
		t.Errorf("what the page says would be removed: %q", said)
	}
	if have(long, lately, live, unknown, childA, childB) != 6 {
		t.Fatal("asking what would go removed something")
	}

	pass()
	if n := have(long, childA, childB); n != 0 {
		t.Errorf("%d of the device ended 40 days ago and the two it looked after are still there", n)
	}
	if n := have(lately, live, unknown); n != 3 {
		t.Errorf("of the three that should stay, %d did", n)
	}
	s.p.mu.Lock()
	runs := len(s.p.tasks)
	_, kept := s.p.tasks["run3"]
	stamped := s.p.devices[unknown].Ended
	s.p.mu.Unlock()
	if runs != 1 || !kept {
		t.Errorf("after the pass %d runs are left, the live device's among them: %v", runs, kept)
	}
	if stamped.IsZero() || now.Sub(stamped) > time.Minute || stamped.Sub(now) > time.Minute {
		t.Errorf("a device ended on an unknown day was given %v, not the day of the pass", stamped)
	}
	wrote := 0
	s.p.mu.Lock()
	events := append([]Event(nil), s.p.events...)
	s.p.mu.Unlock()
	for _, e := range events {
		if strings.HasPrefix(e.What, "Removed device long-gone ("+long+") with 2 runs: its access was ended 40 days ago, and the Settings page says to after 30") ||
			strings.HasPrefix(e.What, "Removed device child-a ("+childA+") with 1 run: the device that looked after it, long-gone, was removed") ||
			strings.HasPrefix(e.What, "Removed device child-b ("+childB+") with 0 runs: the device that looked after it, long-gone, was removed") {
			wrote++
		}
	}
	if wrote != 3 {
		t.Errorf("the activity record has %d of the three lines about what was removed", wrote)
	}

	// It all comes back the same from the store: what went is gone there
	// too, and the day given to the device of an unknown day was kept.
	back, err := OpenPortal(s.p.dir)
	if err != nil {
		t.Fatal(err)
	}
	back.mu.Lock()
	n, again := len(back.devices), back.devices[unknown]
	back.mu.Unlock()
	if again == nil || again.Ended.IsZero() {
		t.Errorf("read back, the device of an unknown day has no day")
	}
	if want := have(lately, live, unknown); n < want || back.devices[long] != nil || back.devices[childA] != nil {
		t.Errorf("read back there are %d devices, and what was removed is among them: %v %v", n, back.devices[long] != nil, back.devices[childA] != nil)
	}

	// Ten days is ten days: the one ended ten days ago goes when the rule
	// says nine, and not when it is switched off.
	if bad, err := s.p.ChangeSettings("administrator", map[string]string{"ended_remove_days": "0"}); err != nil || len(bad) != 0 {
		t.Fatalf("switching the rule off: %v %v", bad, err)
	}
	if said := s.p.PurgePreview(); said != "" {
		t.Errorf("with every rule off the page says %q", said)
	}
	pass()
	if have(lately) != 1 {
		t.Fatal("a device was removed with the rule switched off")
	}
	if got := s.p.Cfg().EndedRemoveDays; got != 0 {
		t.Errorf("switched off, the rule reads %d", got)
	}
	if bad, err := s.p.ChangeSettings("administrator", map[string]string{"ended_remove_days": "9"}); err != nil || len(bad) != 0 {
		t.Fatalf("setting the rule to nine days: %v %v", bad, err)
	}
	pass()
	if have(lately) != 0 || have(live, unknown) != 2 {
		t.Errorf("at nine days: the one ended ten days ago is still there (%d), or another went (%d of 2 left)", have(lately), have(live, unknown))
	}
	// Put back to thirty, it is kept as "never set", like any default.
	if bad, err := s.p.ChangeSettings("administrator", map[string]string{"ended_remove_days": "30"}); err != nil || len(bad) != 0 {
		t.Fatalf("setting the rule back: %v %v", bad, err)
	}
	s.p.mu.Lock()
	keptAs := s.p.Settings.EndedRemoveDays
	s.p.mu.Unlock()
	if keptAs != 0 || s.p.Cfg().EndedRemoveDays != 30 {
		t.Errorf("thirty days is kept as %d and read as %d", keptAs, s.p.Cfg().EndedRemoveDays)
	}
}
