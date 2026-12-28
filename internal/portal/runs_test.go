// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A job's page says how its runs stand before it lists any, narrows the
// list to one state, and turns it a page at a time.
func TestAJobsRunsAreCountedByState(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	now := time.Now()
	s.p.mu.Lock()
	j := &Job{ID: "bbbb01", Title: "A wide job", When: "now", Created: now, LastRun: now, Runs: 1, Reboot: "never", Select: model.Selection{Mode: "none"}}
	s.p.jobs[j.ID] = j
	s.p.put("jobs", j.ID, j)
	s.p.done()
	states := map[string]int{"done": 230, "failed": 7, "queued": 12, "canceled": 1}
	n := 0
	for state, many := range states {
		for i := 0; i < many; i++ {
			tok, _ := s.p.NewEnrollToken()
			id, _, err := s.p.Enroll(tok, fmt.Sprintf("%s-%03d", state, i))
			if err != nil {
				t.Fatal(err)
			}
			n++
			s.p.mu.Lock()
			task := &model.Task{ID: fmt.Sprintf("tb%04d", n), JobID: j.ID, JobTitle: j.Title, DeviceID: id, Created: now, NotAfter: now.Add(time.Hour), State: state}
			s.p.tasks[task.ID] = task
			s.p.put("tasks", task.ID, task)
			s.p.done()
		}
	}
	admin := s.account("the-admin", "admin")
	shown := func(page string) int { return strings.Count(page, `<details class="run"`) }
	_, page := admin.get("/jobs/bbbb01")
	for _, chip := range []string{
		`<a class="chip on" href="/jobs/bbbb01">every run <span class="count">250</span></a>`,
		`<a class="chip" href="/jobs/bbbb01?state=failed">failed <span class="count">7</span></a>`,
		`<a class="chip" href="/jobs/bbbb01?state=queued">queued <span class="count">12</span></a>`,
		`<a class="chip" href="/jobs/bbbb01?state=done">done <span class="count">230</span></a>`,
		`<a class="chip" href="/jobs/bbbb01?state=canceled">canceled <span class="count">1</span></a>`,
	} {
		if !strings.Contains(page, chip) {
			t.Errorf("the job's page has no %s", chip)
		}
	}
	if strings.Index(page, ">failed <span") > strings.Index(page, ">done <span") || strings.Contains(page, ">running <span") {
		t.Error("what failed does not come before what is done, or a state no run is in has a chip")
	}
	if shown(page) != runsMost || !strings.Contains(page, fmt.Sprintf("The first %d of 250 are shown", runsMost)) || !strings.Contains(page, fmt.Sprintf(`href="/jobs/bbbb01?from=%d">Next %d</a>`, runsMost, runsMost)) {
		t.Errorf("the first page shows %d of 250 runs", shown(page))
	}
	if _, page := admin.get(fmt.Sprintf("/jobs/bbbb01?from=%d", 2*runsMost)); shown(page) != 250-2*runsMost || !strings.Contains(page, fmt.Sprintf("%d to 250 of 250 are shown", 2*runsMost+1)) {
		t.Errorf("the last page shows %d runs", shown(page))
	}
	_, failed := admin.get("/jobs/bbbb01?state=failed")
	if shown(failed) != 7 || strings.Count(failed, "<strong>failed-00") != 7 || !strings.Contains(failed, `<a class="chip on" href="/jobs/bbbb01?state=failed">`) ||
		!strings.Contains(failed, `<span class="count">250</span></header>`) || strings.Contains(failed, "are shown") {
		t.Errorf("narrowed to what failed, the page shows %d runs", shown(failed))
	}
	if _, page := admin.get("/jobs/bbbb01?state=done&q=done-00"); shown(page) != 10 || !strings.Contains(page, `href="/jobs/bbbb01?q=done-00&amp;state=done">done <span class="count">10</span>`) || strings.Contains(page, ">failed <span") {
		t.Errorf("a search within a state shows %d runs, and counts only what it finds", shown(page))
	}
	if _, page := admin.get("/jobs/bbbb01?state=running"); shown(page) != 0 || !strings.Contains(page, "No run is running.") {
		t.Errorf("a state no run is in shows %d runs", shown(page))
	}
	// A job with runs in one state alone has nothing to choose between.
	s.p.mu.Lock()
	one := &Job{ID: "bbbb02", Title: "A narrow job", When: "now", Created: now, LastRun: now, Runs: 1, Reboot: "never", Select: model.Selection{Mode: "none"}}
	s.p.jobs[one.ID] = one
	task := &model.Task{ID: "tb9999", JobID: one.ID, JobTitle: one.Title, DeviceID: "nobody", Created: now, NotAfter: now.Add(time.Hour), State: "done"}
	s.p.tasks[task.ID] = task
	s.p.done()
	if _, page := admin.get("/jobs/bbbb02"); shown(page) != 1 || strings.Contains(page, "every run") {
		t.Error("a job whose runs are all in one state offers states to choose between")
	}
}
