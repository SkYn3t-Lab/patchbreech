// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The limits of the settings that shape how a run goes.
const (
	stepWaitMost = 7 * 24 * 60 // minutes between turns
	aheadMost    = 7 * 24      // hours of downloading ahead
	warnMost     = 60          // minutes of countdown before a restart
	defersMost   = 8           // times a restart may be put off
	changesMost  = 10000       // updates in one run
)

// stepsFit puts away the settings that mean nothing for this job and says
// what is wrong with the others.
func (j *Job) stepsFit() error {
	if j.Rollout != "canary" {
		j.StepFirst, j.StepShare = 0, 0
	}
	if j.Rollout == "" && len(j.Order) == 0 {
		j.StepWait = 0
	}
	if j.AfterJob == "" {
		j.AfterPercent = 0
	} else if j.AfterPercent == 0 {
		j.AfterPercent = 100
	}
	if j.WarnMinutes == 0 {
		j.Defers = 0
	}
	for _, n := range []struct {
		v, min, max int
		words       string
	}{
		{j.StepFirst, 0, 100000, "the devices that go first are a number from 0 to 100000"},
		{j.StepShare, 0, 100, "a step is a share of the devices from 0 to 100 percent"},
		{j.StepWait, 0, stepWaitMost, "the wait between steps is at most 7 days"},
		{j.AfterPercent, 0, 100, "the share of the earlier job's devices that must succeed is from 1 to 100 percent"},
		{j.AheadHours, 0, aheadMost, "updates are downloaded at most 7 days ahead"},
		{j.WarnMinutes, 0, warnMost, "the warning before a restart is at most 60 minutes"},
		{j.Defers, 0, defersMost, "a restart may be put off at most 8 times"},
		{j.Select.Most, 0, changesMost, "one run installs at most 10000 updates when limited"},
	} {
		if n.v < n.min || n.v > n.max {
			return errors.New(n.words)
		}
	}
	if j.Until.Equal(time.Unix(0, 0)) {
		return errors.New("the date until which late devices are taken in cannot be read")
	}
	return nil
}

// afterFits says what is wrong with the job a job waits for. id is the job
// being changed, empty for a new one. Callers hold the lock.
func (p *Portal) afterFits(id string, j *Job) error {
	seen := map[string]bool{}
	for next := j.AfterJob; next != ""; {
		e := p.jobs[next]
		switch {
		case e == nil:
			return errors.New("the job this one waits for does not exist")
		case next == id || seen[next]:
			return errors.New("jobs cannot wait for one another in a circle")
		}
		seen[next] = true
		next = e.AfterJob
	}
	return nil
}

// latestRun is the runs of the newest start of a job among those made after
// since. Callers hold the lock.
func (p *Portal) latestRun(jobID string, since time.Time) []*model.Task {
	var run string
	var newest time.Time
	for _, t := range p.tasks {
		if t.JobID == jobID && t.Created.After(since) && (run == "" || t.Created.After(newest)) {
			run, newest = t.Run, t.Created
		}
	}
	if run == "" {
		return nil
	}
	var out []*model.Task
	for _, t := range p.tasks {
		if t.JobID == jobID && t.Run == run {
			out = append(out, t)
		}
	}
	return out
}

func unfinished(state string) bool { return state == "held" || state == "queued" || state == "running" }

// earlierDone says whether a job that is due may start as far as the job it
// waits for goes. It waits while the earlier one has not finished a run
// since this one last started. When too few of its devices succeeded, this
// start is passed over and said so. Callers hold the lock.
func (p *Portal) earlierDone(j *Job, now time.Time) bool {
	if j.AfterJob == "" {
		return true
	}
	why := "the job it waits for was deleted"
	if e := p.jobs[j.AfterJob]; e != nil {
		tasks := p.latestRun(j.AfterJob, j.LastRun)
		done := 0
		for _, t := range tasks {
			if unfinished(t.State) {
				return false
			}
			if t.State == "done" {
				done++
			}
		}
		if len(tasks) == 0 {
			return false
		}
		if done*100 >= j.AfterPercent*len(tasks) {
			return true
		}
		why = fmt.Sprintf("only %d of the %d devices of %s succeeded, and it needs %d percent", done, len(tasks), strconv.Quote(e.Title), j.AfterPercent)
	}
	j.LastRun = now
	if j.When != "recurring" {
		j.Enabled = false
	}
	p.note("portal", fmt.Sprintf("Did not start job %q: %s", j.Title, why))
	p.put("jobs", j.ID, j)
	return false
}

// spreadOf is how long after the start of its window a device begins, the
// same every time for one job and device. The last tenth of the window is
// left free, so that a device that asks for work a little late still starts.
func spreadOf(jobID, deviceID string, window time.Duration) time.Duration {
	room := uint64(window / time.Second * 9 / 10)
	if room == 0 {
		return 0
	}
	h := sha256.Sum256([]byte(jobID + "/" + deviceID))
	return time.Duration(binary.BigEndian.Uint64(h[:8])%room) * time.Second
}

// timed sets when a queued run may start and until when, its window opening
// at from. Callers hold the lock.
func (p *Portal) timed(t *model.Task, j *Job, now, from time.Time) {
	window := time.Duration(t.Window) * time.Second
	start := from
	if j != nil && j.Spread {
		start = from.Add(spreadOf(j.ID, t.DeviceID, window))
	}
	t.NotBefore, t.NotAfter = time.Time{}, from.Add(window)
	if start.After(now) {
		t.NotBefore = start
	}
}

// takeIn gives the latest run of a job to the devices that have joined its
// choice since it started, and gives their turn back to the devices that
// were away when it was theirs, until the date the job says. Callers hold
// the lock.
func (p *Portal) takeIn(j *Job, now time.Time) {
	if !j.Enabled || j.LastRun.IsZero() || !j.Awaiting.IsZero() {
		return
	}
	if !now.Before(j.Until) {
		if !j.Until.IsZero() && j.When != "recurring" {
			j.Enabled = false
			p.put("jobs", j.ID, j)
		}
		return
	}
	run := p.latestRun(j.ID, time.Time{})
	// A job on many devices that nobody has said yes to stays as it is.
	if len(run) == 0 || p.large(j) && j.Approved != p.sumOf(j) {
		return
	}
	have := map[string]*model.Task{}
	wave, held, stopped := 0, false, false
	for _, t := range run {
		have[t.DeviceID] = t
		wave = max(wave, t.Wave)
		held = held || t.State == "held"
		if !unfinished(t.State) && t.State != "done" && (j.Rollout != "" || len(j.Order) > 0) {
			stopped = true // the roll-out goes no further
		}
	}
	var all []Device
	for _, d := range p.devices {
		all = append(all, p.tagged(d))
	}
	targets := j.targets(all)
	slices.SortFunc(targets, func(a, b Device) int { return strings.Compare(a.Name, b.Name) })
	hosts := hostsAmong(targets)
	window := time.Duration(run[0].Window) * time.Second
	var steps []model.Step
	n := 0
	for _, d := range targets {
		t := have[d.ID]
		switch {
		case t == nil && !stopped:
			if steps == nil {
				steps = j.steps(p.scripts)
			}
			t = p.taskOf(j, &d, steps, run[0].Run, window, now)
			t.Wave = wave
			// A machine that others live on goes after them.
			for guest, host := range hosts {
				if g := have[guest]; host == d.ID && g != nil && unfinished(g.State) {
					t.After = append(t.After, g.ID)
				}
			}
			slices.Sort(t.After)
			if held || len(t.After) > 0 {
				t.State = "held"
			} else {
				p.timed(t, j, now, now)
			}
		case t != nil && t.State == "timed-out" && t.Started.IsZero() && p.askedSince(&d, t.Finished):
			t.State, t.Finished, t.Results = "queued", time.Time{}, nil
			p.timed(t, j, now, now)
		default:
			continue
		}
		p.tasks[t.ID] = t
		p.put("tasks", t.ID, t)
		have[d.ID] = t
		n++
	}
	if n > 0 {
		p.note("portal", fmt.Sprintf("Job %q took in %s that joined later or came back", j.Title, text.Plural(n, "device")))
		p.advance(run[0].Run, now)
	}
}

// askedSince says whether a device, or the agent that looks after it, has
// asked for work since a moment: it is back.
func (p *Portal) askedSince(d *Device, then time.Time) bool {
	if parent := p.devices[d.Parent]; parent != nil {
		return parent.LastPoll.After(then)
	}
	return d.LastPoll.After(then)
}

// aheadFor is a download the device can make now for work that is coming:
// a run that waits for its start time, or a job that is due within the
// hours the job says. Each is handed out once. coming holds the start times
// this device waits for, by job, so that ten thousand devices asking do not
// each go through every run again. Callers hold the lock.
func (p *Portal) aheadFor(d *Device, coming map[string]time.Time, now time.Time) *model.Task {
	for _, j := range p.jobs {
		if j.AheadHours <= 0 || !j.Enabled || j.Select.Mode == "" || j.Select.Mode == "none" {
			continue
		}
		within := time.Duration(j.AheadHours) * time.Hour
		due := coming[j.ID]
		if due.Sub(now) > within {
			due = time.Time{}
		}
		if due.IsZero() {
			next := j.next()
			if j.When == "once" && j.LastRun.IsZero() {
				next = j.At
			}
			if !next.After(now) || next.Sub(now) > within || len(j.targets([]Device{p.tagged(d)})) == 0 {
				continue
			}
			due = next
		}
		key := j.ID + "/" + d.ID
		if p.fetched[key].Equal(due) {
			continue
		}
		if p.fetched == nil {
			p.fetched = map[string]time.Time{}
		}
		p.fetched[key] = due
		t := p.taskOf(j, d, j.steps(p.scripts), "", time.Until(due), now)
		t.Ahead, t.State = true, "running"
		t.Steps = slices.DeleteFunc(slices.Clone(t.Steps), func(s model.Step) bool { return s.Kind != "apply" })
		return t
	}
	return nil
}

// jobExtras are those settings as a request to the API and the setup kept as
// a file write them.
type jobExtras struct {
	StepFirst    int    `json:"step_first,omitempty"`
	StepShare    int    `json:"step_share,omitempty"`
	StepWait     int    `json:"step_wait,omitempty"`
	AfterJob     string `json:"after_job,omitempty"`
	AfterPercent int    `json:"after_percent,omitempty"`
	TakeUntil    string `json:"take_until,omitempty"`
	Spread       bool   `json:"spread,omitempty"`
	AheadHours   int    `json:"ahead_hours,omitempty"`
	WarnMinutes  int    `json:"warn_minutes,omitempty"`
	Defers       int    `json:"defers,omitempty"`
	MaxChanges   int    `json:"max_changes,omitempty"`
	// TellByMail and CoOwners are accounts by name; TellWebhooks is
	// webhooks by name, or by ID.
	TellByMail   []string `json:"tell_by_mail,omitempty"`
	TellWebhooks []string `json:"tell_webhooks,omitempty"`
	CoOwners     []string `json:"co_owners,omitempty"`
}

// put sets them on a job.
func (x jobExtras) put(j *Job) error {
	j.StepFirst, j.StepShare, j.StepWait = x.StepFirst, x.StepShare, x.StepWait
	j.AfterJob, j.AfterPercent, j.Spread, j.AheadHours = x.AfterJob, x.AfterPercent, x.Spread, x.AheadHours
	j.WarnMinutes, j.Defers, j.Select.Most = x.WarnMinutes, x.Defers, x.MaxChanges
	j.TellAccounts, j.TellWebhooks, j.CoOwners = slices.Clone(x.TellByMail), slices.Clone(x.TellWebhooks), slices.Clone(x.CoOwners)
	j.Until = time.Time{}
	if x.TakeUntil != "" {
		at, err := time.Parse(time.RFC3339, x.TakeUntil)
		if err != nil {
			return errors.New(`"take_until" is a date and time such as 2026-10-08T03:00:00Z`)
		}
		j.Until = at
	}
	return nil
}

func extrasOf(j *Job) jobExtras {
	x := jobExtras{StepFirst: j.StepFirst, StepShare: j.StepShare, StepWait: j.StepWait, AfterJob: j.AfterJob, AfterPercent: j.AfterPercent,
		Spread: j.Spread, AheadHours: j.AheadHours, WarnMinutes: j.WarnMinutes, Defers: j.Defers, MaxChanges: j.Select.Most,
		TellByMail: slices.Clone(j.TellAccounts), TellWebhooks: slices.Clone(j.TellWebhooks), CoOwners: slices.Clone(j.CoOwners)}
	if !j.Until.IsZero() {
		x.TakeUntil = j.Until.UTC().Format(time.RFC3339)
	}
	return x
}

// jobTitle is the title of a job, and jobTitled the job with a title and how
// many there are.
func (p *Portal) jobTitle(id string) string {
	p.mu.Lock()
	defer p.done()
	if j := p.jobs[id]; j != nil {
		return j.Title
	}
	return ""
}

func (p *Portal) jobTitled(title string) (id string, found int) {
	p.mu.Lock()
	defer p.done()
	for _, j := range p.jobs {
		if j.Title == title {
			id, found = j.ID, found+1
		}
	}
	return id, found
}
