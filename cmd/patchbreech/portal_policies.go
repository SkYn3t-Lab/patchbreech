// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Policies: jobs that stand and patch by themselves.
//
// A policy is a job on a schedule with three things an ordinary job lacks.
// It can name updates it must never install. It can wait some days after an
// update first appears on a device before it installs it there, so that a
// release which turns out to be bad has time to be noticed elsewhere. And
// it can ask for approval before each run. Everything else is a job's: the
// devices and tags, which updates and what installing them may take, the
// window, the roll-out, the restart, the scripts. A policy's runs are a
// job's runs, so they have the same record, logs and safeguards.

// leaves says why a selection leaves an update that its mode would have
// chosen, or nothing if it does not leave it. It is worked out the same way
// by the portal, to show what a policy would do, and by the agent that
// carries it out.
func (s Selection) leaves(u Update) string {
	if why := s.heldAs(u); why != "" {
		return "Held on the portal: " + why + "."
	}
	if why := s.unnamed(u); why != "" {
		return why
	}
	for _, p := range s.Exclude {
		if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(u.Name)); ok {
			return "Never installed by this policy: its name matches " + p + "."
		}
	}
	for _, y := range s.Young {
		if y == u.Provider+"|"+u.Name {
			return "Not yet: it has not been available on this device for as long as the policy waits."
		}
	}
	if imp := impactOf(u); !impactAllowed(s.narrowing(), imp) {
		return "Left for a job that allows it: " + imp.Reason()
	}
	return ""
}

// heldAs is why an update is held on the device the work is for, or nothing.
func (s Selection) heldAs(u Update) string {
	for _, p := range s.Held {
		if (Hold{Pattern: p}).matches(u.Name) {
			return "its name matches " + p
		}
	}
	for _, l := range s.Limits {
		if why := l.over(u.Name, u.Target); why != "" {
			return why
		}
	}
	return ""
}

// wire is the selection as it is sent to an agent. Whatever narrows the
// choice makes the mode one that an agent too old to narrow does not
// recognize, so that it installs nothing rather than everything.
func (s Selection) wire() Selection {
	if s.Only != "" || len(s.Exclude) > 0 || len(s.Young) > 0 || len(s.Held) > 0 || len(s.Limits) > 0 {
		s.Mode, s.Only = s.Mode+"+"+s.Only, ""
	}
	return s
}

// seenKey names one pending update of one version, for remembering when it
// was first seen.
func seenKey(u Update) string { return u.Provider + "|" + u.Name + "|" + u.Target }

// remember records when each pending update was first reported by a
// device, and forgets the ones that are no longer pending.
func (d *Device) remember(now time.Time) {
	seen := map[string]time.Time{}
	if d.Report != nil {
		for _, u := range d.pending() {
			if u.Target == "" {
				continue
			}
			k := seenKey(u)
			if at, ok := d.Seen[k]; ok {
				seen[k] = at
			} else {
				seen[k] = now
			}
		}
	}
	d.Seen = seen
	d.Oldest = oldestOf(d.pending(), seen)
}

// young lists the updates pending on a device that have not been pending
// there for the given number of days.
func (d *Device) young(days int, now time.Time) []string {
	if days <= 0 || d.Report == nil {
		return nil
	}
	var out []string
	for _, u := range d.pending() {
		at, ok := d.Seen[seenKey(u)]
		if u.Target != "" && (!ok || now.Sub(at) < time.Duration(days)*24*time.Hour) {
			out = append(out, u.Provider+"|"+u.Name)
		}
	}
	sort.Strings(out)
	return out
}

// checkPolicy says what is wrong with a job that is to be a policy.
func checkPolicy(j *Job) error {
	switch {
	case j.When != "recurring":
		return errors.New("a policy runs on a schedule: give one")
	case j.Select.Mode != "all" && j.Select.Mode != "security" && j.Select.Mode != "match":
		return errors.New("a policy installs everything, the security fixes, or updates matching a name")
	case j.MinAgeDays < 0 || j.MinAgeDays > 365:
		return errors.New("the days to wait are between 0 and 365")
	case len(j.Select.Exclude) > 50:
		return errors.New("a policy may name at most fifty things never to install")
	}
	for _, p := range j.Select.Exclude {
		if _, err := path.Match(p, ""); err != nil || len(p) > 120 {
			return fmt.Errorf("%q is not a pattern for a name", p)
		}
	}
	return nil
}

// previewRow is what a policy would do on one device if it ran now.
type previewRow struct {
	ID, Name string
	Install  []Update
	Left     []leftRow
	Blocked  int
}

type leftRow struct {
	Update
	Why string
}

// preview works out, from each device's latest report, what a job would
// install on it and what it would leave, without sending anything.
//
// It works on a copy of the devices, without the portal's lock: going
// through every pending update of every device is too long to make every
// agent's report wait for.
func (p *Portal) preview(j *Job, now time.Time) []previewRow {
	rows := p.previewOf(j)
	p.previewFill(j, rows, now)
	return rows
}

// previewOf is the devices a policy covers, by name, with nothing yet
// worked out for any of them: a page that shows fifty of ten thousand
// fills in the fifty (previewFill).
func (p *Portal) previewOf(j *Job) []previewRow {
	var rows []previewRow
	for _, d := range j.targets(p.Devices()) {
		rows = append(rows, previewRow{ID: d.ID, Name: d.Name})
	}
	sort.SliceStable(rows, func(a, b int) bool { return rows[a].Name < rows[b].Name })
	return rows
}

// previewFill works out, for some of a policy's devices, what it would
// install on each and what it would leave, from the devices' lists.
func (p *Portal) previewFill(j *Job, rows []previewRow, now time.Time) {
	at := map[string]int{}
	for i := range rows {
		at[rows[i].ID] = i
	}
	var devices []Device
	for _, d := range p.Devices() {
		if _, ok := at[d.ID]; ok {
			devices = append(devices, d)
		}
	}
	p.each(devices, func(d *Device) {
		if d.Report == nil {
			return
		}
		row := &rows[at[d.ID]]
		sel := j.Select
		sel.Young = d.young(j.MinAgeDays, now)
		chosen, blocked, skipped := sel.pick(d.pending())
		row.Install, row.Blocked = chosen, len(blocked)
		for _, u := range skipped {
			row.Left = append(row.Left, leftRow{u, sel.leaves(u)})
		}
	})
}

// previewCounts is on how many devices a policy would install something
// if it ran now, and how many updates in all. A policy that chooses by
// kind, by what installing takes and by security fix is counted from each
// device's counts; any other needs every covered device's list.
func (p *Portal) previewCounts(j *Job, now time.Time) (devices, updates int) {
	targets := j.targets(p.Devices())
	if j.Select.countable(j.MinAgeDays) {
		for i := range targets {
			if n := j.Select.count(targets[i].Report.sum()); n > 0 {
				devices++
				updates += n
			}
		}
		return devices, updates
	}
	// Any other choice is counted by the database, where the lists are.
	ids := make([]string, 0, len(targets))
	for i := range targets {
		if targets[i].Report != nil {
			ids = append(ids, targets[i].ID)
		}
	}
	switch d, u, err := p.store.chosenCount(j.Select, j.MinAgeDays, now, ids); {
	case err == nil:
		return d, u
	case !errors.Is(err, errNotInSQL):
		logs.Logf("error", "What a policy would install could not be counted by the database; it is counted from the devices' lists", "policy", j.Title, "why", err.Error())
	}
	// A choice the database cannot be sure to count as it is made here is
	// counted from every covered device's list.
	p.each(targets, func(d *Device) {
		if d.Report == nil {
			return
		}
		sel := j.Select
		sel.Young = d.young(j.MinAgeDays, now)
		if chosen, _, _ := sel.pick(d.pending()); len(chosen) > 0 {
			devices++
			updates += len(chosen)
		}
	})
	return devices, updates
}

// ask puts a policy that is due and needs approval into waiting, instead of
// running it. Callers hold the lock.
func (p *Portal) ask(j *Job, now time.Time) {
	j.Awaiting, j.LastRun = now, now
	p.put("jobs", j.ID, j)
	p.note("portal", "Policy "+strconv.Quote(j.Title)+" is due and waits for approval")
}

// expire withdraws a request for approval that nobody answered within the
// policy's window. Callers hold the lock.
func (p *Portal) expire(j *Job, now time.Time) {
	window := time.Duration(j.WindowMinutes) * time.Minute
	if window <= 0 {
		window = 24 * time.Hour
	}
	if !j.Awaiting.IsZero() && now.Sub(j.Awaiting) > window {
		j.Awaiting = time.Time{}
		j.Trouble, j.TroubleSince = troubleLapsed, now
		p.put("jobs", j.ID, j)
		p.note("portal", "Policy "+strconv.Quote(j.Title)+" was not approved in time and did not run")
	}
}

// webPolicies serves the Policies page and the form for a new policy.
func (p *Portal) webPolicies(mux *http.ServeMux, jobForm func(r *http.Request, v view, j *Job, problem string) any, describe func(j Job) jobRow) {
	type row struct {
		jobRow
		Devices, Updates int
		Waiting          bool
		// Trouble is why the policy is not doing its work, in words.
		Trouble string
	}
	mux.HandleFunc("GET /policies", p.signedIn(areaJobs, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		jobs, tasks, _, _, _ := p.snapshot()
		now := time.Now()
		var rows []row
		for i := range jobs {
			j := jobs[i]
			if !j.Policy {
				continue
			}
			out := row{jobRow: describe(j), Waiting: !j.Awaiting.IsZero()}
			if j.Enabled {
				out.Trouble = troubleWords(j.Trouble)
			}
			for _, t := range tasks {
				if t.JobID == j.ID && !t.Created.Before(j.LastRun) && !j.LastRun.IsZero() {
					out.Counts[t.State]++
					out.Total++
				}
			}
			out.Devices, out.Updates = p.previewCounts(&j, now)
			rows = append(rows, out)
		}
		sort.Slice(rows, func(a, b int) bool { return rows[a].Title < rows[b].Title })
		render(w, "policies.html", struct {
			view
			Rows []row
		}{p.view(r, "Policies", "policies", s), rows})
	}))
	mux.HandleFunc("GET /policies/new", p.signedIn(areaJobs, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		j := &Job{Policy: true, When: "recurring", Cron: "0 3 * * *", Reboot: "never", MinAgeDays: 3,
			Select: Selection{Mode: "security", Only: "routine"}}
		render(w, "jobform.html", jobForm(r, p.view(r, "New policy", "policies", s), j, ""))
	}))
}
