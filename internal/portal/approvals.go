// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A second person's yes (OWASP ASVS 2.3.5). Where the setting approve_from
// names a number of devices, a job on that many or more does not run on one
// person's word: it waits until somebody other than who made it, and other
// than who asked for the run, approves it. A job one person made and another
// starts by hand has had two.
//
// The yes to a job that runs on a schedule stands until what the job does is
// changed. That is told by a sum over the job and the scripts it runs, so a
// changed script asks again as well as a changed job.

var errSamePerson = errors.New("this run waits for a second person: somebody other than who made the job, asked for the run or changed a script it uses has to approve it")

// sumOf is what a job does, as one word: the same as long as nobody changes
// the job's devices, updates, scripts, steps, restart or times. Callers hold
// the lock.
func (p *Portal) sumOf(j *Job) string {
	c := *j
	c.Title, c.Description = "", ""
	c.By, c.AskedBy, c.Approved, c.ApprovedBy, c.Changed = "", "", "", "", time.Time{}
	c.Awaiting, c.Trouble, c.TroubleSince = time.Time{}, "", time.Time{}
	c.Enabled, c.Created, c.LastRun, c.Runs = false, time.Time{}, time.Time{}, 0
	c.At = c.At.UTC()
	c.TellAccounts, c.TellWebhooks, c.TellBase, c.Outbox, c.TellProblem, c.CoOwners = nil, nil, "", nil, "", nil
	b, _ := json.Marshal(c)
	h := sha256.New()
	h.Write(b)
	for _, a := range append(append([]model.Action{}, j.Pre...), j.Post...) {
		if s := p.scripts[a.Script]; s != nil {
			b, _ := json.Marshal([]string{s.ID, s.Shell, s.Body})
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// had says whether somebody had a part in what a job would do now: made it
// or last changed it, asked for the run that waits, or changed a script it
// runs since. Callers hold the lock.
func (p *Portal) had(j *Job, who string) bool {
	if who == j.By || who == j.AskedBy {
		return true
	}
	for _, a := range append(append([]model.Action{}, j.Pre...), j.Post...) {
		if s := p.scripts[a.Script]; s != nil && s.By == who && s.Updated.After(j.Changed) {
			return true
		}
	}
	return false
}

// large says whether a job is on so many devices that one person's word does
// not do. Callers hold the lock.
func (p *Portal) large(j *Job) bool {
	from := p.cfg().ApproveFrom
	if from == 0 {
		return false
	}
	var all []Device
	for _, d := range p.devices {
		all = append(all, p.tagged(d))
	}
	return len(j.targets(all)) >= from
}

// start runs a job, or leaves it waiting for a second person where that is
// asked for. who asked for the run, and is empty for one that is due by its
// schedule. Callers hold the lock.
func (p *Portal) start(j *Job, who string, now time.Time) {
	switch {
	case !p.large(j):
	case who == "" && j.When == "recurring" && j.Approved != "" && j.Approved == p.sumOf(j):
	case who != "" && j.By != "" && !p.had(j, who):
		// One made it and another starts it.
		j.Approved, j.ApprovedBy = p.sumOf(j), who
	default:
		j.AskedBy = who
		p.ask(j, now)
		return
	}
	p.launch(j, now)
}

// approve runs a job that waits. Callers hold the lock.
func (p *Portal) approve(j *Job, who string, now time.Time) error {
	if j.Awaiting.IsZero() {
		return errors.New("this " + j.kind() + " is not waiting for approval")
	}
	if p.large(j) {
		if p.had(j, who) {
			return errSamePerson
		}
		j.Approved, j.ApprovedBy = p.sumOf(j), who
	}
	j.Awaiting, j.AskedBy = time.Time{}, ""
	p.note(who, "Approved "+j.kind()+" "+strconv.Quote(j.Title))
	p.launch(j, now)
	return nil
}

// secondFor says, of a job that waits for a second person, from how many
// devices on a job does, and whether who had a part in it; 0 for any other.
func (p *Portal) secondFor(id, who string) (from int, had bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	j := p.jobs[id]
	if j == nil || j.Awaiting.IsZero() || !p.large(j) {
		return 0, false
	}
	return p.cfg().ApproveFrom, p.had(j, who)
}

// kind is what a job is called where it is spoken of, and Kind the same at
// the head of a sentence.
func (j *Job) kind() string {
	if j.Policy {
		return "policy"
	}
	return "job"
}

func (j *Job) Kind() string {
	if j.Policy {
		return "Policy"
	}
	return "Job"
}
