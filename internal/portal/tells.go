// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// Who is told when a job or a policy starts and ends: accounts by mail and
// webhooks by a call, chosen on the job itself. A webhook that is told of
// every job's start or end gets the same call, once.
//
// Mail that could not be handed over waits with its job, is tried again
// later and later, and is given up after a day, as a webhook call is.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

const (
	// tellMost is how many accounts, and how many webhooks, one job may
	// name. lettersMost is how many messages wait with one job.
	tellMost    = 20
	lettersMost = 60
)

// jobLetter is one mail about a run, on its way to one account.
type jobLetter struct {
	Account string    `json:"account"`
	Subject string    `json:"subject"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Tries   int       `json:"tries,omitempty"`
	Next    time.Time `json:"next,omitzero"`
}

// tellFits looks over who a job says is told, and turns a webhook's name
// into its ID. An account is told by its name. Callers hold the lock.
func (p *Portal) tellFits(j *Job) error {
	var accounts, hooks []string
	for _, name := range j.TellAccounts {
		name = strings.TrimSpace(name)
		if name == "" || slices.Contains(accounts, name) {
			continue
		}
		a := p.accounts[name]
		switch {
		case a == nil:
			return errors.New("there is no account called " + strconv.Quote(text.Clip(name, 60)) + " to send mail to")
		case a.Email == "":
			return errors.New("the account " + name + " has no email address, so it cannot be sent mail: give it one on the Accounts page first")
		case !covers(roleLevel(p.roleLocked(a.Role), areaJobs), levelRead):
			return errors.New("the account " + name + " may not see jobs, so it is not told about them: choose another account or give it a role that sees jobs")
		}
		accounts = append(accounts, name)
	}
	for _, name := range j.TellWebhooks {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		at := slices.IndexFunc(p.Webhooks, func(w Webhook) bool { return w.ID == name })
		if at < 0 {
			at = slices.IndexFunc(p.Webhooks, func(w Webhook) bool { return strings.EqualFold(w.Name, name) })
		}
		if at < 0 {
			return errors.New("there is no webhook called " + strconv.Quote(text.Clip(name, 60)) + ": the Webhooks page lists them")
		}
		if id := p.Webhooks[at].ID; !slices.Contains(hooks, id) {
			hooks = append(hooks, id)
		}
	}
	if len(accounts) > tellMost || len(hooks) > tellMost {
		return fmt.Errorf("a job names at most %d accounts and %d webhooks to tell", tellMost, tellMost)
	}
	j.TellAccounts, j.TellWebhooks = accounts, hooks
	return nil
}

// webhookNames are the names of the webhooks with these IDs; one that is
// gone is left out.
func (p *Portal) webhookNames(ids []string) []string {
	p.mu.Lock()
	defer p.done()
	var out []string
	for _, w := range p.Webhooks {
		if slices.Contains(ids, w.ID) {
			out = append(out, w.Name)
		}
	}
	return out
}

// runEnd counts how the runs of one start of a job stand.
type runEnd struct {
	all, done, failed, silent, canceled, skipped int
}

// countRun counts the tasks of a run. A device that was never heard from
// counts as silent, not as failed: it did not try. Callers hold the lock.
func (p *Portal) countRun(run string) (runEnd, *model.Task) {
	var e runEnd
	var one *model.Task
	for _, t := range p.tasks {
		if t.Run != run {
			continue
		}
		one = t
		e.all++
		switch {
		case t.State == "done":
			e.done++
		case t.State == "timed-out" || t.State == "failed" && len(t.Results) > 0 && t.Results[len(t.Results)-1].Name == noResult:
			e.silent++
		case t.State == "canceled":
			e.canceled++
		case t.State == "skipped":
			e.skipped++
		case t.State == "failed" || t.State == "aborted":
			e.failed++
		}
	}
	return e, one
}

// words says how a finished run went, in one clause.
func (e runEnd) words() string {
	parts := []string{fmt.Sprintf("%d succeeded", e.done), fmt.Sprintf("%d failed", e.failed), fmt.Sprintf("%d never answered", e.silent)}
	if e.canceled > 0 {
		parts = append(parts, fmt.Sprintf("%d canceled", e.canceled))
	}
	if e.skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d not started because an earlier device did not finish cleanly", e.skipped))
	}
	return strings.Join(parts, ", ")
}

// startedSaid and finishedSaid are the sentences about a run.
func startedSaid(kind, title string, devices int) string {
	if devices == 0 {
		return fmt.Sprintf("%s %q started and covers no device, so it did nothing.", kind, title)
	}
	return fmt.Sprintf("%s %q started on %s.", kind, title, text.Plural(devices, "device"))
}

func finishedSaid(kind, title string, e runEnd) string {
	return fmt.Sprintf("%s %q finished on %s: %s.", kind, title, text.Plural(e.all, "device"), e.words())
}

// whatRuns says in plain words what a job does. Callers hold the lock.
func (p *Portal) whatRuns(j *Job) string {
	names := map[string]string{}
	for id, s := range p.scripts {
		names[id] = s.Name
	}
	return describeJob(*j, names, map[string]string{}).What
}

// tellStarted tells whoever is to know that a run of j began. Callers hold
// the lock.
func (p *Portal) tellStarted(j *Job, devices int, now time.Time) {
	p.tellRun(j, onStarted, startedSaid(j.Kind(), j.Title, devices), map[string]any{"job": j.ID, "title": j.Title, "devices": devices}, now)
}

// tellRun sends one sentence about a run of j to the webhooks and accounts
// that are told. j is nil when the job was deleted meanwhile. Callers hold
// the lock.
func (p *Portal) tellRun(j *Job, event, say string, data map[string]any, now time.Time) {
	path := "/jobs/" + fmt.Sprint(data["job"])
	var chosen []string
	if j != nil {
		chosen = j.TellWebhooks
	}
	p.tellTo(event, say, path, data, chosen)
	if j == nil || len(j.TellAccounts) == 0 {
		return
	}
	body := say + "\n\nWhat it does: " + p.whatRuns(j) + ".\n\n"
	if j.TellBase != "" {
		body += "The job, with what each device said:\n" + j.TellBase + path + "\n\n"
	} else {
		body += "The job's page in the portal has what each device said.\n\n"
	}
	body += "This was sent by patchbreech because this " + j.kind() + " names your account. To stop it, take your account out of the " + j.kind() + "'s list of who is told.\n"
	letters := slices.Clone(j.Outbox)
	for _, name := range j.TellAccounts {
		letters = append(letters, jobLetter{Account: name, Subject: say, Text: body, At: now})
	}
	if n := len(letters) - lettersMost; n > 0 {
		letters = letters[n:]
		logs.Logf("warn", "More mail waits for a job than is kept, so the oldest was dropped", "job", j.Title)
	}
	j.Outbox = letters
	p.put("jobs", j.ID, j)
}

// runJobMail hands over the mail that waits with jobs. It is a loop of its
// own, because a mail server may take its time and no job should start late
// for it.
func (p *Portal) runJobMail(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		p.sendJobMail(ctx, time.Now())
	}
}

// sendJobMail tries every letter that is due, and keeps what came of it.
func (p *Portal) sendJobMail(ctx context.Context, now time.Time) {
	type due struct {
		job, to string
		letter  jobLetter
		problem string
	}
	var all []due
	p.mu.Lock()
	if p.down == "" {
		for _, id := range slices.Sorted(maps.Keys(p.jobs)) {
			for _, l := range p.jobs[id].Outbox {
				if now.Before(l.Next) {
					continue
				}
				d := due{job: id, letter: l}
				// The account is looked at again: it may have gone, been
				// turned off or lost the permission since.
				switch a := p.accounts[l.Account]; {
				case a == nil || a.Disabled || !covers(roleLevel(p.roleLocked(a.Role), areaJobs), levelRead):
					d.problem = "gone"
				default:
					d.to = a.Email
				}
				all = append(all, d)
			}
		}
	}
	p.mu.Unlock()
	if len(all) == 0 {
		return
	}
	setup, setupErr := p.mailSetupOf()
	for i := range all {
		d := &all[i]
		switch {
		case d.problem != "":
		case setupErr != nil:
			d.problem = setupErr.Error()
		case d.to == "":
			d.problem = "the account " + d.letter.Account + " has no email address"
		default:
			c, cancel := context.WithTimeout(ctx, mailTimeout)
			if err := sendMail(c, setup, letter{To: d.to, Subject: d.letter.Subject, Text: d.letter.Text}); err != nil {
				d.problem = err.Error()
			}
			cancel()
		}
		if d.problem != "" && d.problem != "gone" {
			logs.Logf("warn", "Mail about a job was not sent", "to", d.letter.Account, "why", d.problem)
		}
	}
	p.saved(func() {
		p.mu.Lock()
		defer p.done()
		changed := map[string]bool{}
		for _, d := range all {
			j := p.jobs[d.job]
			if j == nil {
				continue
			}
			at := slices.IndexFunc(j.Outbox, func(l jobLetter) bool {
				return l.Account == d.letter.Account && l.Subject == d.letter.Subject && l.At.Equal(d.letter.At)
			})
			if at < 0 {
				continue
			}
			letters := slices.Clone(j.Outbox)
			switch {
			case d.problem == "" || d.problem == "gone":
				letters = slices.Delete(letters, at, at+1)
				if d.problem == "" {
					j.TellProblem = ""
				}
			case now.Sub(d.letter.At) >= callsKept:
				letters = slices.Delete(letters, at, at+1)
				j.TellProblem = text.Clip("Mail to "+d.letter.Account+" was given up after a day: "+d.problem, 300)
			default:
				letters[at].Next = now.Add(callPauses[min(letters[at].Tries, len(callPauses)-1)])
				letters[at].Tries++
				j.TellProblem = text.Clip("Mail to "+d.letter.Account+" was not sent and is tried again: "+d.problem, 300)
			}
			j.Outbox = letters
			changed[d.job] = true
		}
		for id := range changed {
			p.put("jobs", id, p.jobs[id])
		}
	})
}
