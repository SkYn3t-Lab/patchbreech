// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Updating can stop without anything failing: a device goes quiet, a kind
// of update can no longer be checked, an update waits for weeks because
// nothing that runs takes it, a policy covers no device any more. Each of
// these is counted on the Dashboard page, leads to the devices or the
// policies it is about, and is what an account that asked for it is told
// of by mail (watch_mail.go).

// The reasons a policy is not doing its work, as they are kept.
const (
	troubleNone   = "none"   // it covers no device
	troubleLapsed = "lapsed" // its last run was not approved in time
	troubleNobody = "nobody" // no device took its last run
)

// troubleWords says a policy's trouble to a person.
func troubleWords(trouble string) string {
	switch trouble {
	case troubleNone:
		return "covers no device"
	case troubleLapsed:
		return "was not approved in time"
	case troubleNobody:
		return "no device took its last run"
	}
	return ""
}

// oldestOf is when the update that has waited longest was first seen, of
// those that name the version they bring; the zero time when none waits.
func oldestOf(updates []model.Update, seen map[string]time.Time) time.Time {
	var oldest time.Time
	for _, u := range updates {
		if u.Target == "" || u.Unfinished {
			continue
		}
		if at, ok := seen[seenKey(u)]; ok && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	return oldest
}

// markStuck marks the devices on which an update has waited for at least
// that many days. Nought days marks none.
func markStuck(rows []deviceRow, days int) {
	for i := range rows {
		rows[i].Stuck = days > 0 && rows[i].Waited >= days
	}
}

// troubleOf is why a policy is not doing its work, or nothing. tagged is
// every device with its tags, and tasks the runs the portal holds.
func troubleOf(j *Job, tagged []Device, tasks map[string]*model.Task) string {
	if !j.Policy || !j.Enabled {
		return ""
	}
	if len(j.targets(tagged)) == 0 {
		return troubleNone
	}
	// A run that was not approved in time stays the trouble until the
	// policy is next due: asking again counts as that.
	if j.Trouble == troubleLapsed && !j.LastRun.After(j.TroubleSince) {
		return troubleLapsed
	}
	if !j.LastRun.IsZero() && j.Awaiting.IsZero() {
		runs, timedOut := 0, 0
		for _, t := range tasks {
			if t.JobID == j.ID && !t.Created.Before(j.LastRun) {
				runs++
				if t.State == "timed-out" {
					timedOut++
				}
			}
		}
		if runs > 0 && runs == timedOut {
			return troubleNobody
		}
	}
	return ""
}

// watchPolicies works out every policy's trouble anew and keeps what
// changed, with since when. Callers hold the lock.
func (p *Portal) watchPolicies(now time.Time) {
	var tagged []Device
	for _, j := range p.jobs {
		if !j.Policy {
			continue
		}
		if tagged == nil && j.Enabled {
			for _, d := range p.devices {
				tagged = append(tagged, p.tagged(d))
			}
		}
		if trouble := troubleOf(j, tagged, p.tasks); trouble != j.Trouble {
			j.Trouble, j.TroubleSince = trouble, now
			if trouble == "" {
				j.TroubleSince = time.Time{}
			} else {
				p.note("portal", "Policy "+strconv.Quote(j.Title)+" needs attention: "+strings.Replace("it "+troubleWords(trouble), "it no ", "no ", 1))
			}
			p.put("jobs", j.ID, j)
		}
	}
}

// policiesInTrouble is how many policies are not doing their work.
func policiesInTrouble(jobs []Job) int {
	n := 0
	for i := range jobs {
		if jobs[i].Policy && jobs[i].Enabled && jobs[i].Trouble != "" {
			n++
		}
	}
	return n
}

// watchEvery is how often the portal looks at what needs attention.
const watchEvery = 10 * time.Minute

// runWatch looks a minute after the start and then every ten minutes.
func (p *Portal) runWatch(ctx context.Context) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = watchEvery
		p.watchPass(time.Now())
	}
}

// watchPass is one look: the policies, then whoever is to be told.
func (p *Portal) watchPass(now time.Time) {
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		if p.down == "" {
			p.watchPolicies(now)
		}
	})
	p.watchMail(now)
	p.tellAttention(now)
}
