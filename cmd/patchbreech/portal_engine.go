// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Tag groups devices so that jobs can be aimed at the group. A manual tag
// is put on devices by hand. A dynamic tag has a rule and is on every
// device the rule matches, as of that device's latest report.
type Tag struct {
	Name    string `json:"name"`
	Dynamic bool   `json:"dynamic,omitempty"`
	Rule    Rule   `json:"rule,omitempty"`
}

// Rule is what a dynamic tag requires. Every part that is set must hold.
type Rule struct {
	OS       string `json:"os,omitempty"`       // "linux", "windows", ...
	Arch     string `json:"arch,omitempty"`     // "amd64", "arm64", ...
	Name     string `json:"name,omitempty"`     // pattern for the device name, such as web-*
	Provider string `json:"provider,omitempty"` // has this kind of update source
	Security bool   `json:"security,omitempty"` // has a security fix pending
	Pending  bool   `json:"pending,omitempty"`  // has anything pending
	Reboot   bool   `json:"reboot,omitempty"`   // needs a restart
	Clean    bool   `json:"clean,omitempty"`    // has reported and has nothing pending
	// Impact is one of the four classes of what installing takes: the device
	// has an update of that class pending.
	Impact string `json:"impact,omitempty"`
}

func (r Rule) matches(d *Device) bool {
	rep := d.Report
	if rep == nil {
		rep = &Report{}
	}
	if r.OS != "" && !strings.EqualFold(r.OS, rep.OS) {
		return false
	}
	if r.Arch != "" && !strings.EqualFold(r.Arch, rep.Arch) {
		return false
	}
	if r.Name != "" {
		if ok, _ := path.Match(strings.ToLower(r.Name), strings.ToLower(d.Name)); !ok {
			return false
		}
	}
	if r.Provider != "" {
		found := false
		for _, p := range rep.Providers {
			found = found || p == r.Provider
		}
		if !found {
			return false
		}
	}
	pending, security, ofClass := 0, 0, 0
	for _, u := range rep.Updates {
		if u.Blocked == "" && u.Target != "" {
			pending++
			if u.Security {
				security++
			}
			if r.Impact != "" && impactOf(u).Class() == r.Impact {
				ofClass++
			}
		}
	}
	if r.Impact != "" && ofClass == 0 {
		return false
	}
	if r.Clean && (d.Report == nil || pending > 0) {
		return false
	}
	return !(r.Security && security == 0) && !(r.Pending && pending == 0) && !(r.Reboot && !rep.RebootRequired)
}

// describe says what a rule requires, in words.
func (r Rule) describe() string {
	var parts []string
	if r.OS != "" {
		parts = append(parts, "runs "+r.OS)
	}
	if r.Arch != "" {
		parts = append(parts, "is "+r.Arch)
	}
	if r.Name != "" {
		parts = append(parts, "is named like "+r.Name)
	}
	if r.Provider != "" {
		parts = append(parts, "has "+r.Provider+" updates")
	}
	if r.Security {
		parts = append(parts, "has a security fix pending")
	}
	if r.Pending {
		parts = append(parts, "has something pending")
	}
	if r.Reboot {
		parts = append(parts, "needs a restart")
	}
	if r.Clean {
		parts = append(parts, "has nothing pending")
	}
	switch r.Impact {
	case impactRoutine:
		parts = append(parts, "has an update pending that needs no restart and no person")
	case impactRestart:
		parts = append(parts, "has an update pending that needs a restart")
	case impactHands:
		parts = append(parts, "has an update pending that may need a person")
	case impactRestartHands:
		parts = append(parts, "has an update pending that needs a restart and may need a person")
	}
	if len(parts) == 0 {
		return "every device"
	}
	return "every device that " + strings.Join(parts, " and ")
}

// defaultTags are the dynamic tags a new portal starts with.
func defaultTags() []Tag {
	out := []Tag{
		{Name: "security-pending", Dynamic: true, Rule: Rule{Security: true}},
		{Name: "updates-pending", Dynamic: true, Rule: Rule{Pending: true}},
		{Name: "restart-needed", Dynamic: true, Rule: Rule{Reboot: true}},
		{Name: "up-to-date", Dynamic: true, Rule: Rule{Clean: true}},
		{Name: "updates-routine", Dynamic: true, Rule: Rule{Impact: impactRoutine}},
		{Name: "updates-need-restart", Dynamic: true, Rule: Rule{Impact: impactRestart}},
		{Name: "updates-need-hands", Dynamic: true, Rule: Rule{Impact: impactHands}},
		{Name: "updates-need-restart-and-hands", Dynamic: true, Rule: Rule{Impact: impactRestartHands}},
		{Name: "containers", Dynamic: true, Rule: Rule{Provider: "container"}},
	}
	for _, kind := range []string{"apt", "dnf", "zypper", "pacman", "apk", "opkg", "pkg", "freebsd-update", "snap", "flatpak", "windows-update", "winget"} {
		out = append(out, Tag{Name: kind, Dynamic: true, Rule: Rule{Provider: kind}})
	}
	for _, os := range []string{"linux", "windows", "darwin", "freebsd"} {
		out = append(out, Tag{Name: os, Dynamic: true, Rule: Rule{OS: os}})
	}
	for _, arch := range []string{"amd64", "arm64"} {
		out = append(out, Tag{Name: arch, Dynamic: true, Rule: Rule{Arch: arch}})
	}
	return out
}

// Caps is what an agent says it is able and allowed to do.
type Caps struct {
	Root    bool `json:"root"`
	Scripts bool `json:"scripts"`
	Reboot  bool `json:"reboot"`
}

// loadDir reads every JSON file in a directory of the portal's data.
func loadDir[T any](p *Portal, name string, keep func(*T)) {
	os.MkdirAll(filepath.Join(p.dir, name), 0o700)
	files, _ := filepath.Glob(filepath.Join(p.dir, name, "*.json"))
	for _, f := range files {
		var v T
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &v) == nil {
			keep(&v)
		}
	}
}

func (p *Portal) loadWork() {
	p.scripts, p.jobs, p.tasks, p.tags = map[string]*Script{}, map[string]*Job{}, map[string]*Task{}, map[string]*Tag{}
	loadDir(p, "scripts", func(s *Script) { p.scripts[s.ID] = s })
	loadDir(p, "jobs", func(j *Job) { p.jobs[j.ID] = j })
	loadDir(p, "tasks", func(t *Task) { p.tasks[t.ID] = t })
	loadDir(p, "tags", func(t *Tag) { p.tags[t.Name] = t })
}

func (p *Portal) put(kind, id string, v any) error {
	return writeJSON(filepath.Join(p.dir, kind, id+".json"), v)
}

func (p *Portal) drop(kind, id string) { os.Remove(filepath.Join(p.dir, kind, id+".json")) }

// note adds a line to the activity log. Callers hold the lock.
func (p *Portal) note(who, what string) {
	e := Event{time.Now(), who, clip(what, 400)}
	logf("info", e.What, "who", who)
	p.events = append(p.events, e)
	if len(p.events) > 500 {
		p.events = p.events[len(p.events)-500:]
	}
	if f, err := os.OpenFile(filepath.Join(p.dir, "activity.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		b, _ := json.Marshal(e)
		f.Write(append(b, '\n'))
		f.Close()
	}
}

func (p *Portal) loadEvents() {
	b, err := os.ReadFile(filepath.Join(p.dir, "activity.jsonl"))
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > 500 {
		lines = lines[len(lines)-500:]
	}
	for _, l := range lines {
		var e Event
		if json.Unmarshal([]byte(l), &e) == nil {
			p.events = append(p.events, e)
		}
	}
}

// effective fills in a device's full tag list: its manual tags and every
// dynamic tag whose rule it matches. Callers hold the lock.
func (p *Portal) effective(d *Device) {
	seen := map[string]bool{}
	d.Tags = nil
	for _, t := range d.ManualTags {
		if tag := p.tags[t]; tag != nil && !tag.Dynamic && !seen[t] {
			seen[t] = true
			d.Tags = append(d.Tags, t)
		}
	}
	for name, tag := range p.tags {
		if tag.Dynamic && !seen[name] && tag.Rule.matches(d) {
			seen[name] = true
			d.Tags = append(d.Tags, name)
		}
	}
	sort.Strings(d.Tags)
}

// launch queues a job for each of its devices. Callers hold the lock.
func (p *Portal) launch(j *Job, now time.Time) int {
	var all []Device
	for _, d := range p.devices {
		c := *d
		p.effective(&c)
		all = append(all, c)
	}
	window := time.Duration(j.WindowMinutes) * time.Minute
	if window <= 0 {
		window = 24 * time.Hour
	}
	steps := j.steps(p.scripts)
	n := 0
	targets := j.targets(all)
	sort.Slice(targets, func(a, b int) bool { return targets[a].Name < targets[b].Name })
	run := newSecret(6)
	for i, d := range targets {
		// Which turn this device takes: every device its own, the first
		// alone and the rest together, or all together.
		wave := 0
		switch {
		case j.Rollout == "serial":
			wave = i
		case j.Rollout == "canary" && i > 0:
			wave = 1
		}
		state := "queued"
		if wave > 0 {
			state = "held"
		}
		// A policy that waits leaves, on each device, what has not been
		// pending there long enough: so each device gets steps of its own.
		mine := steps
		if young := d.young(j.MinAgeDays, now); len(young) > 0 {
			mine = make([]Step, len(steps))
			copy(mine, steps)
			for k := range mine {
				if mine[k].Kind == "apply" && mine[k].Select != nil {
					sel := j.Select
					sel.Young = young
					sel = sel.wire()
					mine[k].Select = &sel
				}
			}
		}
		t := &Task{
			ID: newSecret(8), JobID: j.ID, JobTitle: j.Title, DeviceID: d.ID,
			Created: now, NotAfter: now.Add(window), State: state, Steps: mine,
			ContinueOnFailure: j.ContinueOnFailure, Retries: j.Retries, RetryDelay: j.RetryDelay,
			Run: run, Wave: wave, Window: int(window / time.Second),
		}
		p.tasks[t.ID] = t
		p.put("tasks", t.ID, t)
		n++
	}
	j.LastRun, j.Runs = now, j.Runs+1
	if j.When != "recurring" {
		j.Enabled = false
	}
	p.put("jobs", j.ID, j)
	p.note("portal", fmt.Sprintf("Started job %q on %s", j.Title, plural(n, "device")))
	return n
}

// advance moves a roll-out on once every device whose turn it was has
// finished: the next devices get their turn if all of those finished
// cleanly, and otherwise the devices still waiting are skipped. Callers
// hold the lock.
func (p *Portal) advance(run string, now time.Time) {
	if run == "" {
		return
	}
	var held []*Task
	next, clean := -1, true
	for _, t := range p.tasks {
		if t.Run != run {
			continue
		}
		switch t.State {
		case "queued", "running":
			return
		case "held":
			held = append(held, t)
			if next == -1 || t.Wave < next {
				next = t.Wave
			}
		case "done":
		default:
			clean = false
		}
	}
	if len(held) == 0 {
		return
	}
	for _, t := range held {
		switch {
		case !clean:
			t.State, t.Finished = "skipped", now
			t.Results = []StepResult{{Kind: "scan", Name: "Not started", Status: "skipped", Output: "A device earlier in this roll-out did not finish cleanly, so the roll-out stopped here."}}
		case t.Wave == next:
			t.State, t.NotAfter = "queued", now.Add(time.Duration(t.Window)*time.Second)
		default:
			continue
		}
		p.put("tasks", t.ID, t)
	}
	if clean {
		p.note("portal", fmt.Sprintf("Roll-out of %q moved on to its next devices", held[0].JobTitle))
	} else {
		p.note("portal", fmt.Sprintf("Roll-out of %q stopped: a device did not finish cleanly, and %s skipped", held[0].JobTitle, plural(len(held), "device")))
	}
}

// tick starts whatever is due and gives up on whatever has waited too long.
func (p *Portal) tick(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cfg := p.cfg()
	if day := now.Format("2006-01-02"); day != p.pruned {
		p.pruned = day
		p.pruneActivity(now)
	}
	for _, j := range p.jobs {
		p.expire(j, now)
		if j.due(now) {
			if j.Policy && j.Approve {
				p.ask(j, now)
			} else {
				p.launch(j, now)
			}
		}
	}
	for _, t := range p.tasks {
		switch {
		case t.State == "queued" && now.After(t.NotAfter):
			t.State, t.Finished = "timed-out", now
			p.put("tasks", t.ID, t)
			p.advance(t.Run, now)
		case t.State == "running" && now.Sub(t.Started) > time.Duration(cfg.RunningHours)*time.Hour:
			t.State, t.Finished = "failed", now
			t.Results = append(t.Results, StepResult{Kind: "scan", Name: "No result", Status: "failed", Output: "The device took the work and never reported back."})
			p.put("tasks", t.ID, t)
			p.advance(t.Run, now)
		case t.State != "queued" && t.State != "running" && t.State != "held" && now.Sub(t.Created) > time.Duration(cfg.JobHistoryDays)*24*time.Hour:
			delete(p.tasks, t.ID)
			p.drop("tasks", t.ID)
		}
	}
}

func (p *Portal) runScheduler(ctx context.Context) {
	for {
		p.tick(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}

// Poll records what a device can do and hands it its next piece of work.
func (p *Portal) Poll(id, secret string, caps Caps) ([]Task, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.devices[id]
	if d == nil || d.Revoked || !sameHash(d.SecretHash, hashOf(secret)) {
		return nil, errDenied
	}
	now := time.Now()
	if d.Caps != caps || now.Sub(d.LastPoll) > time.Minute {
		d.Caps, d.LastPoll = caps, now
		p.saveDevice(d)
	}
	var next *Task
	for _, t := range p.tasks {
		// Work for a device this agent looks after is handed to the agent.
		mine := t.DeviceID == id
		if c := p.devices[t.DeviceID]; c != nil && c.Parent == id && !c.Revoked {
			mine = true
		}
		if mine && t.State == "queued" && !now.After(t.NotAfter) && (next == nil || t.Created.Before(next.Created)) {
			next = t
		}
	}
	if next == nil {
		return []Task{}, nil
	}
	next.State, next.Started = "running", now
	if c := p.devices[next.DeviceID]; c != nil && c.Parent == id {
		next.Target = c.Name
	}
	p.put("tasks", next.ID, next)
	return []Task{*next}, nil
}

// Finish stores the outcome of a piece of work.
func (p *Portal) Finish(id, secret, taskID, state string, results []StepResult) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.devices[id]
	if d == nil || d.Revoked || !sameHash(d.SecretHash, hashOf(secret)) {
		return errDenied
	}
	t := p.tasks[taskID]
	if t == nil || t.State != "running" {
		return errDenied
	}
	who := d.Name
	if t.DeviceID != id {
		c := p.devices[t.DeviceID]
		if c == nil || c.Parent != id {
			return errDenied
		}
		who = c.Name
	}
	switch state {
	case "done", "failed", "aborted", "timed-out":
	default:
		state = "failed"
	}
	if len(results) > 50 {
		results = results[:50]
	}
	for i := range results {
		r := &results[i]
		r.Kind, r.Name, r.Status, r.Output = clip(r.Kind, 16), clip(r.Name, 120), clip(r.Status, 16), clip(r.Output, 16000)
		if len(r.Items) > 5000 {
			r.Items = r.Items[:5000]
		}
		for k := range r.Items {
			it := &r.Items[k]
			it.Provider, it.Name, it.From, it.To, it.Status, it.Detail = clip(it.Provider, 32), clip(it.Name, 255), clip(it.From, 255), clip(it.To, 255), clip(it.Status, 16), clip(it.Detail, 400)
		}
	}
	t.State, t.Finished, t.Results = state, time.Now(), results
	p.put("tasks", t.ID, t)
	p.note(who, fmt.Sprintf("Job %q finished: %s", t.JobTitle, state))
	p.advance(t.Run, time.Now())
	return nil
}
