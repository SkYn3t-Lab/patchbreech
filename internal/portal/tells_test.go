// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// person makes an account with an address.
func (s *site) person(name, role string) *visitor {
	s.t.Helper()
	v := s.account(name, role)
	s.p.mu.Lock()
	s.p.accounts[name].Email = name + "@example.com"
	s.p.saveAccounts()
	s.p.done()
	return v
}

func (s *site) mailTo(f *fakeMail) {
	s.t.Helper()
	f.trust(s.t)
	s.p.mailPassword = f.password
	bad, err := s.p.ChangeSettings("administrator", map[string]string{"mail_host": "127.0.0.1", "mail_port": strconv.Itoa(f.port()), "mail_from": "portal@example.com", "mail_user": f.user})
	if err != nil || len(bad) != 0 {
		s.t.Fatal(bad, err)
	}
}

func TestWhoAJobNamesIsToldWhenItStartsAndEnds(t *testing.T) {
	defer logs.Reset()
	s, l, f := newSite(t), newListener(t), newFakeMail(t, true, false)
	s.mailTo(f)
	s.person("ada", "viewer")
	hook := hooked(t, s, l, formJSON, onPaused) // told of nothing about jobs
	j := &Job{Title: "nightly", Devices: []string{s.device, s.other}, When: "now", Reboot: "always", Enabled: true,
		Select: model.Selection{Mode: "none"}, TellAccounts: []string{"ada"}, TellWebhooks: []string{"OPS"}, TellBase: "https://portal.example"}
	if err := s.p.SaveJob("ann", j); err != nil {
		t.Fatal(err)
	}
	if len(j.TellWebhooks) != 1 || j.TellWebhooks[0] != hook.ID {
		t.Fatalf("the webhook's name became %v", j.TellWebhooks)
	}
	s.p.sendWaiting(context.Background(), time.Now())
	s.p.sendWaiting(context.Background(), time.Now())
	s.p.sendJobMail(context.Background(), time.Now())
	if got := l.got(); len(got) != 1 || !strings.Contains(got[0], `"event":"job.started"`) || !strings.Contains(got[0], `started on 2 devices.`) {
		t.Errorf("at the start the webhook was told %v", got)
	}
	if got, _, _ := f.got(); len(got) != 1 || !strings.Contains(got[0], "started on 2 devices") {
		t.Errorf("at the start %d messages went: %v", len(got), got)
	}
	// Both devices stay away until the window is over.
	s.p.tick(time.Now().Add(25 * time.Hour))
	s.p.sendWaiting(context.Background(), time.Now())
	s.p.sendJobMail(context.Background(), time.Now())
	got := l.got()
	if len(got) != 1 || !strings.Contains(got[0], "finished on 2 devices: 0 succeeded, 0 failed, 2 never answered.") {
		t.Errorf("at the end the webhook was told %v", got)
	}
	if mails, _, _ := f.got(); len(mails) != 2 || !strings.Contains(mails[1], "2 never answered") || !strings.Contains(mails[1], "https://portal.example/jobs/") {
		t.Errorf("at the end %d messages went: %v", len(mails), mails)
	}
}

func TestMailAboutAJobThatIsNotTakenIsTriedAgainAndGivenUp(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.person("ada", "viewer")
	j := &Job{Title: "x", Devices: []string{s.device}, When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}, TellAccounts: []string{"ada"}}
	if err := s.p.SaveJob("ann", j); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s.p.sendJobMail(context.Background(), now)
	got := func() Job {
		s.p.mu.Lock()
		defer s.p.done()
		return *s.p.jobs[j.ID]
	}
	if kept := got(); len(kept.Outbox) != 1 || kept.Outbox[0].Tries != 1 || !strings.Contains(kept.TellProblem, "mail is not set up") {
		t.Fatalf("kept %+v %q", kept.Outbox, kept.TellProblem)
	}
	s.p.sendJobMail(context.Background(), now.Add(25*time.Hour))
	if kept := got(); len(kept.Outbox) != 0 || !strings.Contains(kept.TellProblem, "given up") {
		t.Errorf("kept %+v %q", kept.Outbox, kept.TellProblem)
	}
}

func TestWhoMayBeNamedOnAJob(t *testing.T) {
	s := newSite(t)
	s.account("noaddress", "viewer")
	s.person("ada", "viewer")
	for _, c := range []struct {
		accounts, hooks, owners []string
		want                    string
	}{
		{accounts: []string{"nobody"}, want: "there is no account"},
		{accounts: []string{"noaddress"}, want: "no email address"},
		{hooks: []string{"gone"}, want: "there is no webhook"},
		{owners: []string{"nobody"}, want: "there is no account"},
		{accounts: []string{"ada", "ada"}, owners: []string{"noaddress"}},
	} {
		err := s.p.SetPeople("ann", s.job, People{&c.accounts, &c.hooks, &c.owners}, "")
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%v %v %v: %v", c.accounts, c.hooks, c.owners, err)
		}
	}
}

func TestACoOwnerHandlesOneJobAndNoOther(t *testing.T) {
	s := newSite(t)
	bo := s.account("bo", "viewer")
	other := &Job{Title: "other", Devices: []string{s.device}, When: "recurring", Cron: "0 3 * * *", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}}
	if err := s.p.SaveJob("ann", other); err != nil {
		t.Fatal(err)
	}
	if status, body := bo.post("/jobs/"+s.job+"/disable", nil); !refused(status, body) {
		t.Errorf("before it was named: %d %s", status, body)
	}
	owners := []string{"bo"}
	if err := s.p.SetPeople("ann", s.job, People{CoOwners: &owners}, ""); err != nil {
		t.Fatal(err)
	}
	if status, body := bo.post("/jobs/"+s.job+"/disable", nil); status != http.StatusSeeOther {
		t.Errorf("a co-owner may turn it off: %d %s", status, body)
	}
	if _, page := bo.get("/jobs/" + s.job); !strings.Contains(page, "/jobs/"+s.job+"/enable") || strings.Contains(page, "/jobs/"+s.job+"/delete") {
		t.Error("a co-owner is offered what it may do and no more")
	}
	for _, path := range []string{"/jobs/" + other.ID + "/disable", "/jobs/" + s.job + "/delete", "/jobs/" + s.job + "/clone"} {
		if status, body := bo.post(path, nil); !refused(status, body) {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if status, body := bo.post("/jobs/"+s.job+"/people", url.Values{}); !refused(status, body) {
		t.Errorf("a co-owner names no co-owners: %d %s", status, body)
	}
}
