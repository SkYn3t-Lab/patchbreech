// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// The co-owners of a job or a policy, and the page that says who is told of
// it and who else may handle it.
//
// A co-owner may run, approve and skip the one job that names it, turn it on
// and off and cancel its waiting runs, without the permission to do that to
// every job. Nothing else is given: what the job does to devices still needs
// the co-owner's own permissions, and only somebody with the permission for
// jobs names co-owners.

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// coActions is what a co-owner may tell a job to do.
var coActions = []string{"run", "approve", "skip", "enable", "disable"}

// ownersFit looks over the accounts a job names as co-owners. Callers hold
// the lock.
func (p *Portal) ownersFit(j *Job) error {
	var owners []string
	for _, name := range j.CoOwners {
		name = strings.TrimSpace(name)
		if name == "" || slices.Contains(owners, name) {
			continue
		}
		a := p.accounts[name]
		switch {
		case a == nil:
			return errors.New("there is no account called " + strconv.Quote(text.Clip(name, 60)) + " to name as a co-owner")
		case !covers(roleLevel(p.roleLocked(a.Role), areaJobs), levelRead):
			return errors.New("the account " + name + " may not see jobs, so it cannot be a co-owner: give it a role that sees jobs")
		}
		owners = append(owners, name)
	}
	if len(owners) > tellMost {
		return errors.New("a job has at most " + strconv.Itoa(tellMost) + " co-owners")
	}
	j.CoOwners = owners
	return nil
}

// coOwns says whether an account is a co-owner of a job.
func (p *Portal) coOwns(id, who string) bool {
	p.mu.Lock()
	defer p.done()
	j := p.jobs[id]
	return j != nil && slices.Contains(j.CoOwners, who)
}

// jobOfTask is the job a run belongs to.
func (p *Portal) jobOfTask(task string) string {
	p.mu.Lock()
	defer p.done()
	if t := p.tasks[task]; t != nil {
		return t.JobID
	}
	return ""
}

// mayHandle refuses somebody who has neither the permission for jobs nor is
// a co-owner of this one.
func (p *Portal) mayHandle(r *http.Request, job string) error {
	if can(r, areaJobs, levelWrite) || p.coOwns(job, actor(r)) {
		return nil
	}
	return &refusal{why: lacking(roleOf(r), areaJobs, levelWrite)}
}

// People is who a job tells and who else may handle it. A nil list is left
// as it is.
type People struct {
	Accounts, Webhooks, CoOwners *[]string
}

// SetPeople changes who is told of a job and who co-owns it. What the job
// does is not changed, so an approval it has still stands. base is the
// portal's address, for the links in what is sent.
func (p *Portal) SetPeople(who, id string, to People, base string) error {
	p.mu.Lock()
	defer p.done()
	was := p.jobs[id]
	if was == nil {
		return errDenied
	}
	j := *was
	if to.Accounts != nil {
		j.TellAccounts = *to.Accounts
	}
	if to.Webhooks != nil {
		j.TellWebhooks = *to.Webhooks
	}
	if to.CoOwners != nil {
		j.CoOwners = *to.CoOwners
	}
	if err := p.tellFits(&j); err != nil {
		return err
	}
	if err := p.ownersFit(&j); err != nil {
		return err
	}
	if base != "" {
		j.TellBase = base
	}
	p.jobs[id] = &j
	p.note(who, "Changed who is told of "+j.kind()+" "+strconv.Quote(j.Title)+" and who co-owns it")
	return p.put("jobs", id, &j)
}

// accountPicks is every account that may be named on a job: one that may
// sign in and sees jobs, and for mail one with an address.
func (p *Portal) accountPicks(mail bool) []pick {
	p.mu.Lock()
	defer p.done()
	var out []pick
	for name, a := range p.accounts {
		if a.Disabled || mail && a.Email == "" || !covers(roleLevel(p.roleLocked(a.Role), areaJobs), levelRead) {
			continue
		}
		out = append(out, pick{ID: name, Label: name, Note: a.Email})
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Label) < strings.ToLower(out[b].Label) })
	return out
}

func (p *Portal) webhookPicks() []pick {
	p.mu.Lock()
	defer p.done()
	var out []pick
	for _, w := range p.Webhooks {
		c := pick{ID: w.ID, Label: w.Name}
		if w.Off {
			c.Note = "turned off"
		}
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Label) < strings.ToLower(out[b].Label) })
	return out
}

// peoplePickers are the three lists a form offers, with what is ticked.
type peoplePickers struct {
	PickMail, PickHooks, PickOwners picker
}

func (p *Portal) peoplePickers(r *http.Request, accounts, webhooks, owners []string) peoplePickers {
	return peoplePickers{
		pickerOf("mail-accounts", "tell_account", "account with an email address", p.accountPicks(true), accounts, r.PostFormValue("find_tell_account")),
		pickerOf("webhooks", "tell_webhook", "webhook", p.webhookPicks(), webhooks, r.PostFormValue("find_tell_webhook")),
		pickerOf("accounts", "co_owner", "account", p.accountPicks(false), owners, r.PostFormValue("find_co_owner")),
	}
}

// webPeople serves the page of one job's people, and what the pickers ask
// for.
func (p *Portal) webPeople(mux *http.ServeMux) {
	mux.HandleFunc("GET /pick/mail-accounts", p.signedIn(areaJobs, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		answerPick(w, r, areaJobs, p.accountPicks(true))
	}))
	mux.HandleFunc("GET /pick/accounts", p.signedIn(areaJobs, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		answerPick(w, r, areaJobs, p.accountPicks(false))
	}))
	mux.HandleFunc("GET /pick/webhooks", p.signedIn(areaJobs, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		answerPick(w, r, areaJobs, p.webhookPicks())
	}))
	show := func(w http.ResponseWriter, r *http.Request, s *session, problem string, status int) {
		p.mu.Lock()
		j := p.jobs[r.PathValue("id")]
		var one Job
		if j != nil {
			one = *j
		}
		p.done()
		if j == nil {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost {
			one.TellAccounts, one.TellWebhooks, one.CoOwners = r.PostForm["tell_account"], r.PostForm["tell_webhook"], r.PostForm["co_owner"]
		}
		nav := "jobs"
		if one.Policy {
			nav = "policies"
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
		}
		render(w, "people.html", struct {
			view
			peoplePickers
			Job     Job
			Problem string
		}{p.view(r, "Who is told of "+one.Title, nav, s), p.peoplePickers(r, one.TellAccounts, one.TellWebhooks, one.CoOwners), one, problem})
	}
	mux.HandleFunc("GET /jobs/{id}/people", p.signedIn(areaJobs, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, "", http.StatusOK)
	}))
	mux.HandleFunc("POST /jobs/{id}/people", p.signedIn(areaJobs, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		r.ParseForm()
		if finding(r, "tell_account", "tell_webhook", "co_owner") {
			show(w, r, s, "", http.StatusOK)
			return
		}
		accounts, hooks, owners := r.PostForm["tell_account"], r.PostForm["tell_webhook"], r.PostForm["co_owner"]
		if err := p.SetPeople(actor(r), r.PathValue("id"), People{&accounts, &hooks, &owners}, p.address(r)); err != nil {
			show(w, r, s, capital(err.Error())+".", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/jobs/"+r.PathValue("id"), http.StatusSeeOther)
	}))
}
