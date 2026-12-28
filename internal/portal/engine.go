// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Tag groups devices so that jobs can be aimed at the group. A manual tag
// is put on devices by hand. A dynamic tag has a rule and is on every
// device the rule matches, as of that device's latest report.
type Tag struct {
	Name    string `json:"name"`
	Dynamic bool   `json:"dynamic,omitempty"`
	Rule    Rule   `json:"rule,omitempty"`
	// Importance is how much hangs on the devices that carry the tag, one
	// of importances or empty for "says nothing", and Deadlines are what
	// their security fixes are held to where that is not the portal's own.
	Importance string    `json:"importance,omitempty"`
	Deadlines  Deadlines `json:"deadlines,omitzero"`
	// Expected are names of devices, in lower case and in order, that get
	// this tag when they enroll (devicelist.go).
	Expected []string `json:"expected,omitempty"`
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
	Clean    bool   `json:"clean,omitempty"`    // has reported, could check everything and has nothing pending
	// Impact is one of the four classes of what installing takes: the device
	// has an update of that class pending.
	Impact string `json:"impact,omitempty"`
}

func (r Rule) matches(d *Device) bool {
	rep := d.Report
	if rep == nil {
		rep = &model.Report{}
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
	sum := rep.Summed()
	pending, security, ofClass := sum.Installable, sum.InstallableSecurity, 0
	if r.Impact != "" {
		ofClass = sum.Takes[r.Impact]
	}
	if r.Impact != "" && ofClass == 0 {
		return false
	}
	if r.Clean && (d.Report == nil || pending > 0 || sum.Unfinished > 0 || len(rep.Errors) > 0) {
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
	case model.ImpactRoutine:
		parts = append(parts, "has an update pending that needs no restart and no person")
	case model.ImpactRestart:
		parts = append(parts, "has an update pending that needs a restart")
	case model.ImpactHands:
		parts = append(parts, "has an update pending that may need a person")
	case model.ImpactRestartHands:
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
		{Name: "updates-routine", Dynamic: true, Rule: Rule{Impact: model.ImpactRoutine}},
		{Name: "updates-need-restart", Dynamic: true, Rule: Rule{Impact: model.ImpactRestart}},
		{Name: "updates-need-hands", Dynamic: true, Rule: Rule{Impact: model.ImpactHands}},
		{Name: "updates-need-restart-and-hands", Dynamic: true, Rule: Rule{Impact: model.ImpactRestartHands}},
		{Name: "containers", Dynamic: true, Rule: Rule{Provider: "container"}},
	}
	for _, kind := range []string{"apt", "dnf", "zypper", "pacman", "apk", "opkg", "openwrt", "pkg", "freebsd-update", "openbsd-pkg", "syspatch", "openbsd-release", "pkgin", "xbps", "portage", "slackpkg", "opnsense", "opnsense-release", "pfsense", "truenas", "nixos", "nixos-flake", "guix-system", "ips", "snap", "flatpak", "windows-update", model.WindowsDriverKind, model.WindowsOptionalKind, "winget", "winget-user", updates.StoreKind, "chocolatey", "scoop", "pipx", "uv", "npm", "cargo", "go", "gem", "rustup", "pip", "office", "appimage", "nix", "guix", "lockfile", "editor-extensions", "clamav-signatures", "suricata-rules", "pihole-blocklists", updates.ReleaseKind, updates.SelfKind, updates.GitKind, model.FwupdKind, model.DellKind, model.HPKind, model.LenovoKind, model.InsideKind} {
		out = append(out, Tag{Name: kind, Dynamic: true, Rule: Rule{Provider: kind}})
	}
	for _, os := range []string{"linux", "windows", "darwin", "freebsd", "openbsd", "netbsd", "dragonfly", "illumos", "solaris"} {
		out = append(out, Tag{Name: os, Dynamic: true, Rule: Rule{OS: os}})
	}
	for _, arch := range []string{"amd64", "arm64"} {
		out = append(out, Tag{Name: arch, Dynamic: true, Rule: Rule{Arch: arch}})
	}
	return out
}

// put keeps a script, job, run or tag, and drop forgets one. Callers hold
// the lock. A tag that is kept or forgotten is a change to the tags, which
// every device's own list of tags was worked out from.
func (p *Portal) put(kind, id string, v any) error {
	p.touch(kind + "/" + id)
	if kind == "tags" {
		p.tagsNow++
	}
	return p.wrote(p.store.put(kind, id, v))
}

func (p *Portal) drop(kind, id string) {
	p.touch(kind + "/" + id)
	if kind == "tags" {
		p.tagsNow++
	}
	p.wrote(p.store.drop(kind, id))
}

// note adds a line to the activity log. Callers hold the lock.
func (p *Portal) note(who, what string) {
	e := Event{time.Now(), who, text.Clip(what, 400)}
	logs.Logf("info", e.What, "who", who)
	p.events = append(p.events, e)
	if len(p.events) > eventsHeld {
		p.events = p.events[len(p.events)-eventsHeld:]
	}
	p.wrote(p.store.note(e))
}

// effective works out a device's full tag list: its manual tags and every
// dynamic tag whose rule it matches. Callers hold the lock.
func (p *Portal) effective(d *Device) []string {
	seen := map[string]bool{}
	var tags []string
	for _, t := range d.ManualTags {
		if tag := p.tags[t]; tag != nil && !tag.Dynamic && !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	for name, tag := range p.tags {
		if tag.Dynamic && !seen[name] && tag.Rule.matches(d) {
			seen[name] = true
			tags = append(tags, name)
		}
	}
	sort.Strings(tags)
	return tags
}

// tagsOf is a device's full tag list, worked out once and kept with the
// device. Working it out reads every pending update of the device for
// every rule, which is too much to do for every device on every page.
//
// The list follows from two things only, the device and the portal's tags,
// and it is worked out again when either has changed since: a device that
// is saved forgets its list (saveDevice), and every tag that is kept or
// forgotten, and everything being read back from the store, moves tagsNow
// on, which no kept list then matches. Nothing else may change a device or
// a tag. The list is shared by everybody who is given the device, so nobody
// may change it. Callers hold the lock.
func (p *Portal) tagsOf(d *Device) []string {
	if d.tagsAt != p.tagsNow || p.tagsNow == 0 {
		tags := p.effective(d)
		d.tagsKept, d.tagsAt = tags[:len(tags):len(tags)], p.tagsNow
	}
	return d.tagsKept
}

// tagged is a copy of a device with its full tag list filled in. Callers
// hold the lock.
func (p *Portal) tagged(d *Device) Device {
	c := *d
	c.Tags = p.tagsOf(d)
	return c
}

// launch queues a job for each of its devices. Callers hold the lock.
func (p *Portal) launch(j *Job, now time.Time) int {
	var all []Device
	for _, d := range p.devices {
		all = append(all, p.tagged(d))
	}
	window := time.Duration(j.WindowMinutes) * time.Minute
	if window <= 0 {
		window = 24 * time.Hour
	}
	steps := j.steps(p.scripts)
	n := 0
	targets := j.targets(all)
	turns := j.inTurn(targets)
	run := newSecret(6)
	made := map[string]*model.Task{}
	for i, d := range targets {
		t := p.taskOf(j, &d, steps, run, window, now)
		t.Wave = turns[i]
		if t.Wave > 0 {
			t.State = "held"
		} else {
			p.timed(t, j, now, now)
		}
		made[d.ID] = t
		n++
	}
	guestsFirst(j, targets, made)
	for _, t := range made {
		p.tasks[t.ID] = t
		p.put("tasks", t.ID, t)
	}
	j.LastRun, j.Runs = now, j.Runs+1
	// One that takes in devices until a date stays enabled until then, so
	// that disabling it stops that; it never starts a second time.
	if j.When != "recurring" && !now.Before(j.Until) {
		j.Enabled = false
	}
	p.put("jobs", j.ID, j)
	p.note("portal", fmt.Sprintf("Started job %q on %s", j.Title, text.Plural(n, "device")))
	p.tellStarted(j, n, now)
	return n
}

// taskOf is a job's work for one device in one run, queued. Callers hold
// the lock.
func (p *Portal) taskOf(j *Job, d *Device, steps []model.Step, run string, window time.Duration, now time.Time) *model.Task {
	// A policy that waits leaves, on each device, what has not been
	// pending there long enough: so each device gets steps of its own.
	mine := steps
	if young := p.youngOf(d, j.MinAgeDays, now); len(young) > 0 {
		mine = make([]model.Step, len(steps))
		copy(mine, steps)
		for k := range mine {
			if mine[k].Kind == "apply" && mine[k].Select != nil {
				sel := j.Select
				sel.Young = young
				sel = sel.Wire()
				mine[k].Select = &sel
			}
		}
	}
	return &model.Task{
		ID: newSecret(8), JobID: j.ID, JobTitle: j.Title, DeviceID: d.ID,
		Created: now, NotAfter: now.Add(window), State: "queued", Steps: mine,
		ContinueOnFailure: j.ContinueOnFailure, Retries: j.Retries, RetryDelay: j.RetryDelay,
		Run: run, Window: int(window / time.Second),
		Warn: j.WarnMinutes, Defers: j.Defers,
	}
}

// advance moves a roll-out on once every device whose turn it was has
// finished: the next devices get their turn if all of those finished
// cleanly, and otherwise the devices still waiting are skipped. Callers
// hold the lock.
func (p *Portal) advance(run string, now time.Time) {
	if run == "" {
		return
	}
	// Work that waits for other work of a turn that has begun, and not for
	// the turn, goes on whatever the rest of the run is doing.
	turn := -1
	for _, t := range p.tasks {
		if t.Run == run && t.State != "held" {
			turn = max(turn, t.Wave)
		}
	}
	for _, t := range p.tasks {
		if t.Run == run && t.State == "held" && len(t.After) > 0 && t.Wave <= turn && p.afterDone(t) {
			p.began(t, now)
			p.put("tasks", t.ID, t)
		}
	}
	var held []*model.Task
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
		p.tellFinished(run)
		return
	}
	for _, t := range held {
		switch {
		case !clean:
			t.State, t.Finished = "skipped", now
			t.Results = []model.StepResult{{Kind: "scan", Name: "Not started", Status: "skipped", Output: "A device earlier in this roll-out did not finish cleanly, so the roll-out stopped here."}}
		case t.Wave == next:
			if !p.afterDone(t) {
				continue // a guest in the same turn goes first
			}
			p.began(t, now)
			// The wait between turns, counted from when the last one ended.
			if j := p.jobs[t.JobID]; j != nil && j.StepWait > 0 {
				p.timed(t, j, now, now.Add(time.Duration(j.StepWait)*time.Minute))
			}
		default:
			continue
		}
		p.put("tasks", t.ID, t)
	}
	if clean {
		p.note("portal", fmt.Sprintf("Roll-out of %q moved on to its next devices", held[0].JobTitle))
	} else {
		p.note("portal", fmt.Sprintf("Roll-out of %q stopped: a device did not finish cleanly, and %s skipped", held[0].JobTitle, text.Plural(len(held), "device")))
		p.tellFinished(run)
	}
}

// noResult is the name of the step that says a device took the work and
// never reported back.
const noResult = "No result"

// tick starts whatever is due and gives up on whatever has waited too long.
func (p *Portal) tick(now time.Time) {
	p.mu.Lock()
	defer p.done()
	if p.down != "" {
		return // nothing it started could be saved
	}
	p.tellFresh(now)
	cfg := p.cfg()
	if day := now.Format("2006-01-02"); day != p.pruned {
		p.pruned = day
		p.pruneActivity(now)
		p.purge(now, false)
	}
	for _, j := range p.jobs {
		p.expire(j, now)
		p.takeIn(j, now)
		if j.due(now) && p.earlierDone(j, now) {
			if j.Policy && j.Approve {
				j.AskedBy = ""
				p.ask(j, now)
			} else {
				p.start(j, "", now)
			}
		}
	}
	for _, t := range p.tasks {
		switch {
		case t.State == "queued" && now.After(t.NotAfter):
			t.State, t.Finished = "timed-out", now
			p.put("tasks", t.ID, t)
			p.checkEnded(t)
			p.advance(t.Run, now)
		case t.State == "running" && now.Sub(t.Started) > time.Duration(cfg.RunningHours+t.Defers)*time.Hour+time.Duration(t.Warn)*time.Minute:
			t.State, t.Finished = "failed", now
			t.Results = append(t.Results, model.StepResult{Kind: "scan", Name: noResult, Status: "failed", Output: "The device took the work and never reported back."})
			p.put("tasks", t.ID, t)
			p.checkEnded(t)
			p.advance(t.Run, now)
		case t.State != "queued" && t.State != "running" && t.State != "held" && now.Sub(t.Created) > time.Duration(cfg.JobHistoryDays)*24*time.Hour:
			delete(p.tasks, t.ID)
			p.drop("tasks", t.ID)
		}
	}
}

func (p *Portal) runScheduler(ctx context.Context) {
	for {
		p.saved(func() { p.tick(time.Now()) })
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}

// Poll records what a device can do and hands it its next piece of work.
func (p *Portal) Poll(id, secret string, caps model.Caps) ([]model.Task, error) {
	p.mu.Lock()
	defer p.done()
	d := p.devices[id]
	if d == nil || d.Revoked || !sameHash(d.SecretHash, hostos.HashOf(secret)) {
		return nil, errDenied
	}
	now := time.Now()
	if d.Caps != caps || now.Sub(d.LastPoll) > time.Minute {
		d.Caps, d.LastPoll = caps, now
		p.savePolled(d)
	}
	var next *model.Task
	coming := map[string]time.Time{} // when this device's turn of a job comes
	for _, t := range p.tasks {
		if t.DeviceID == id && t.State == "queued" && t.NotBefore.After(now) {
			coming[t.JobID] = t.NotBefore
		}
		// Work for a device this agent looks after is handed to the agent.
		mine := t.DeviceID == id
		if c := p.devices[t.DeviceID]; c != nil && c.Parent == id && !c.Revoked {
			mine = true
		}
		if mine && t.State == "queued" && !now.After(t.NotAfter) && !now.Before(t.NotBefore) && (next == nil || t.Created.Before(next.Created)) {
			next = t
		}
	}
	if next == nil {
		if caps.Ahead {
			if t := p.aheadFor(d, coming, now); t != nil {
				return []model.Task{p.withHolds(*t)}, nil
			}
		}
		return []model.Task{}, nil
	}
	next.State, next.Started = "running", now
	if c := p.devices[next.DeviceID]; c != nil && c.Parent == id {
		next.Target = c.Name
	}
	p.put("tasks", next.ID, next)
	return []model.Task{p.withHolds(*next)}, nil
}

// Finish stores the outcome of a piece of work.
func (p *Portal) Finish(id, secret, taskID, state string, results []model.StepResult) error {
	p.mu.Lock()
	defer p.done()
	d := p.devices[id]
	if d == nil || d.Revoked || !sameHash(d.SecretHash, hostos.HashOf(secret)) {
		return errDenied
	}
	t := p.tasks[taskID]
	if t == nil {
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
	if t.State != "running" {
		// An agent that had no answer to its result sends it again, and
		// the first one may have arrived all the same: then it has its
		// answer now, and nothing is recorded twice.
		if t.State == state && !t.Started.IsZero() && !t.Finished.IsZero() {
			return nil
		}
		return errDenied
	}
	if len(results) > 50 {
		results = results[:50]
	}
	for i := range results {
		r := &results[i]
		r.Kind, r.Name, r.Status, r.Output = text.Clip(r.Kind, 16), text.Clip(r.Name, 120), text.Clip(r.Status, 16), text.Clip(r.Output, 16000)
		if len(r.Items) > 5000 {
			r.Items = r.Items[:5000]
		}
		for k := range r.Items {
			it := &r.Items[k]
			it.Provider, it.Name, it.From, it.To, it.Status, it.Detail = text.Clip(it.Provider, 32), text.Clip(it.Name, 255), text.Clip(it.From, 255), text.Clip(it.To, 255), text.Clip(it.Status, 16), text.ClipWords(it.Detail, 400)
		}
	}
	t.State, t.Finished, t.Results = state, time.Now(), results
	p.put("tasks", t.ID, t)
	p.checkEnded(t)
	// The day's work: the run by how it ended, the updates it installed
	// and could not, and a restart it began. An update nobody can say is
	// installed is counted by itself: among the installed it would be the
	// very claim that cannot be made, and among the failed it would call a
	// failure what may well be there.
	installed, failed, unsure, restarts := 0, 0, 0, 0
	for _, r := range results {
		for _, it := range r.Items {
			if model.Changes(r.Kind) {
				break // software named by a job is no update
			}
			switch it.Status {
			case "installed":
				installed++
			case "failed":
				failed++
			case updates.Unconfirmed:
				unsure++
			}
		}
		if r.Kind == "reboot" && r.Status == "ok" && r.Output != model.NoRestartWords {
			restarts++
		}
	}
	p.count(t.Finished, "runs:"+state, 1)
	p.count(t.Finished, "installed", installed)
	p.count(t.Finished, "install_failed", failed)
	p.count(t.Finished, "install_unconfirmed", unsure)
	p.count(t.Finished, "restarts", restarts)
	p.note(who, fmt.Sprintf("Job %q finished: %s", t.JobTitle, state))
	p.advance(t.Run, time.Now())
	return nil
}
