// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// A device keeps since when its scans could not check something, and when
// the update that has waited on it longest was first seen.
func TestADeviceKeepsSinceWhen(t *testing.T) {
	one, two, three := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	d := &Device{LastSeen: one, Report: &model.Report{Errors: map[string]string{"apt": "a source is away"}}}
	d.sinceUnchecked()
	d.LastSeen = two
	d.sinceUnchecked()
	if !d.UncheckedSince.Equal(one) {
		t.Errorf("not checked since %v, want the first report that said so", d.UncheckedSince)
	}
	d.Report = &model.Report{}
	d.sinceUnchecked()
	if !d.UncheckedSince.IsZero() {
		t.Errorf("with everything checked again, not checked since %v", d.UncheckedSince)
	}

	first := model.Update{Provider: "apt", Name: "openssl", Current: "1", Target: "2"}
	later := model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2"}
	noVersion := model.Update{Provider: "container", Name: "web", Blocked: updates.ContainerPinned}
	d.Report = &model.Report{Updates: []model.Update{noVersion, first}}
	d.remember(one)
	d.Report = &model.Report{Updates: []model.Update{noVersion, first, later}}
	d.remember(two)
	if !d.Oldest.Equal(one) {
		t.Errorf("the oldest update is of %v, want %v", d.Oldest, one)
	}
	d.Report = &model.Report{Updates: []model.Update{noVersion, later}}
	d.remember(three)
	if !d.Oldest.Equal(two) {
		t.Errorf("with the first installed, the oldest is of %v, want %v", d.Oldest, two)
	}
	d.Report = &model.Report{Updates: []model.Update{noVersion}}
	d.remember(three)
	if !d.Oldest.IsZero() {
		t.Errorf("with nothing that names a version waiting, the oldest is of %v", d.Oldest)
	}
}

// What needs attention is counted from the moment it had lasted as long as
// the settings say, and what became so after somebody was last told is new.
func TestWhatNeedsAttentionIsCounted(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	fine := func() *model.Report { return &model.Report{OS: "linux", Interval: 3600, Updates: []model.Update{}} }
	devices := []Device{
		{ID: "a", Name: "silent-long", LastSeen: ago(30), Report: fine()},
		{ID: "b", Name: "silent-overnight", LastSeen: ago(8), Report: fine()},
		{ID: "c", Name: "unchecked-long", LastSeen: now, UncheckedSince: ago(30), Report: fine()},
		{ID: "d", Name: "unchecked-an-hour", LastSeen: now, UncheckedSince: ago(1), Report: fine()},
		{ID: "e", Name: "waiting-long", LastSeen: now, Oldest: ago(40 * 24), Report: fine()},
		{ID: "f", Name: "waiting-a-week", LastSeen: now, Oldest: ago(7 * 24), Report: fine()},
		{ID: "g", Name: "ended", LastSeen: ago(900), Revoked: true, Report: fine()},
		{ID: "h", Name: "never-reported"},
		{ID: "i", Name: "silent-and-waiting", LastSeen: ago(50), Oldest: ago(90 * 24), Report: fine()},
	}
	jobs := []Job{
		{Title: "Nightly", Policy: true, Enabled: true, Trouble: troubleNone, TroubleSince: ago(2)},
		{Title: "Switched off", Policy: true, Trouble: troubleNone, TroubleSince: ago(2)},
		{Title: "Fine", Policy: true, Enabled: true},
	}
	cfg := Settings{SilentHours: 24, UncheckedHours: 24, StuckDays: 30}
	all := attentionOf(devices, jobs, cfg, now, time.Time{})
	if all.Silent != 2 || all.Unchecked != 1 || all.Stuck != 1 || all.Policies != 1 || all.fresh() != 5 {
		t.Errorf("counted %+v, want 2 silent, 1 not checked, 1 waiting, 1 policy, all new", all)
	}
	// Told three hours ago: the device silent for thirty hours was news six
	// hours ago, the policy two hours ago.
	since := attentionOf(devices, jobs, cfg, now, ago(3))
	if since.Silent != 2 || since.NewSilent != 0 || since.NewUnchecked != 0 || since.NewStuck != 0 || since.NewPolicies != 1 || len(since.Named) != 1 || since.Named[0] != "Nightly: covers no device" {
		t.Errorf("since three hours ago %+v, want the policy alone as new", since)
	}
	if never := attentionOf(devices, jobs, Settings{SilentHours: 24, UncheckedHours: 24}, now, time.Time{}); never.Stuck != 0 {
		t.Errorf("with the rule off, %d devices are counted as waiting too long", never.Stuck)
	}

	if o := buildOverviewWith(devices, nil, 0, now, 30); o.Stuck != 1 || o.StuckDays != 30 {
		t.Errorf("the overview counts %d devices waiting %d days", o.Stuck, o.StuckDays)
	}
	if ids, words, ok := overviewOfWith(devices, now, "state", "stuck", 30); !ok || len(ids) != 1 || !ids["e"] || words == "" {
		t.Errorf("the devices behind that count are %v", ids)
	}
	subject, text := attentionLetter(all, cfg, "https://portal.example")
	for _, want := range []string{"2 devices have stopped reporting: nothing has come from them for 24 hours", "https://portal.example/?of=state:silent", "https://portal.example/?of=state:unchecked",
		"On 1 device an update has waited 30 days or longer", "https://portal.example/?of=state:stuck", "      Nightly: covers no device", "https://portal.example/policies", "untick that there"} {
		if !strings.Contains(text, want) {
			t.Errorf("the mail does not say %q:\n%s", want, text)
		}
	}
	if subject != "Updating needs attention: 2 devices stopped reporting, 1 device could not check for updates, 1 device with an update waiting too long, 1 policy not doing its work" {
		t.Errorf("the subject is %q", subject)
	}
}

// A policy that covers no device, whose run was not approved in time, or
// whose last run no device took is found, said on its page and counted on
// the Dashboard page; one that does its work again is in trouble no more.
func TestAPolicyThatDoesNotDoItsWorkIsFound(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	now := time.Now()
	policy := func(title string, j Job) *Job {
		t.Helper()
		j.Title, j.Policy, j.When, j.Cron, j.Reboot, j.Enabled, j.Select = title, true, "recurring", "0 3 * * *", "never", true, model.Selection{Mode: "security"}
		if err := s.p.SaveJob(builtIn, &j); err != nil {
			t.Fatal(err)
		}
		return &j
	}
	none := policy("Covers nothing", Job{Tags: []string{"web"}})
	lapsed := policy("Never approved", Job{Devices: []string{s.device}, Approve: true})
	nobody := policy("Nobody home", Job{Devices: []string{s.other}})
	trouble := func(id string) string {
		s.p.mu.Lock()
		defer s.p.done()
		return s.p.jobs[id].Trouble
	}
	locked := func(fn func()) {
		s.p.mu.Lock()
		defer s.p.done()
		fn()
	}
	locked(func() {
		j := s.p.jobs[lapsed.ID]
		s.p.ask(j, now.Add(-25*time.Hour))
		s.p.expire(j, now)
		k := s.p.jobs[nobody.ID]
		s.p.launch(k, now.Add(-time.Hour))
		for _, task := range s.p.tasks {
			if task.JobID == k.ID {
				task.State = "timed-out"
			}
		}
	})
	s.p.watchPass(now)
	if a, b, c := trouble(none.ID), trouble(lapsed.ID), trouble(nobody.ID); a != troubleNone || b != troubleLapsed || c != troubleNobody {
		t.Fatalf("the three are in trouble as %q, %q and %q", a, b, c)
	}
	v := s.account("the-viewer", "viewer")
	_, page := v.get("/policies")
	for _, want := range []string{`<span class="label danger">covers no device</span>`, `<span class="label danger">was not approved in time</span>`, `<span class="label danger">no device took its last run</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the Policies page does not say %s", want)
		}
	}
	if _, dash := v.get("/dashboard"); !strings.Contains(dash, `<strong>3</strong><span>policies that are not doing their work</span>`) {
		t.Error("the Dashboard page does not count three policies")
	}
	_, _, _, _, events := s.p.snapshot()
	said := ""
	for _, e := range events {
		said += e.What + "\n"
	}
	if !strings.Contains(said, `Policy "Covers nothing" needs attention: it covers no device`) {
		t.Error("the activity record does not say that a policy covers no device")
	}

	// Each does its work again.
	if err := s.p.SetDeviceTags(builtIn, s.device, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	locked(func() {
		s.p.jobs[lapsed.ID].LastRun = now.Add(time.Minute)
		for _, task := range s.p.tasks {
			if task.JobID == nobody.ID {
				task.State = "done"
			}
		}
	})
	s.p.watchPass(now.Add(10 * time.Minute))
	if a, b, c := trouble(none.ID), trouble(lapsed.ID), trouble(nobody.ID); a+b+c != "" {
		t.Errorf("after each did its work the three are in trouble as %q, %q and %q", a, b, c)
	}
}

// An account that asks is told by mail what is new, once, with where to
// see it; what it was told of is not sent again, and when no mail can be
// sent the account page says why and nothing counts as told.
func TestMailWhenUpdatingStops(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	f := newFakeMail(t, true, false)
	f.trust(t)
	if bad, err := s.p.ChangeSettings("administrator", map[string]string{"mail_host": "127.0.0.1", "mail_port": strconv.Itoa(f.port()), "mail_from": "portal@example.org", "mail_user": f.user}); err != nil || len(bad) != 0 {
		t.Fatal(bad, err)
	}
	s.p.mailPassword = f.password

	ann := s.account("ann", "viewer")
	if status, page := ann.post("/account/alerts", url.Values{"alerts": {"1"}}); status != http.StatusBadRequest || !strings.Contains(page, "Give your account an email address first") {
		t.Errorf("asking with no email address: %d", status)
	}
	if status, _ := ann.post("/account/profile", url.Values{"email": {"ann@example.com"}, "current": {"ann-password-12345"}}); status != http.StatusSeeOther {
		t.Fatalf("giving an address: %d", status)
	}
	if status, _ := ann.post("/account/alerts", url.Values{"alerts": {"1"}}); status != http.StatusSeeOther {
		t.Fatalf("asking to be told: %d", status)
	}
	if _, page := ann.get("/account"); !strings.Contains(page, `name="alerts" value="1" checked`) || !strings.Contains(page, "Nothing has been sent yet") {
		t.Error("the account page does not show the box ticked and that nothing was sent")
	}

	now := time.Now()
	told := func() (time.Time, string) {
		s.p.mu.Lock()
		defer s.p.done()
		return s.p.accounts["ann"].AlertsTold, s.p.accounts["ann"].AlertsProblem
	}
	read := func(n int) (string, string) {
		t.Helper()
		messages, _, _ := f.got()
		if len(messages) != n {
			t.Fatalf("%d messages have arrived, want %d", len(messages), n)
		}
		msg, _ := mail.ReadMessage(strings.NewReader(messages[n-1]))
		body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
		if to := msg.Header.Get("To"); to != "ann@example.com" {
			t.Errorf("the mail is to %q", to)
		}
		return msg.Header.Get("Subject"), string(body)
	}
	// Nothing needs attention: nothing is sent.
	s.p.watchPass(now)
	if messages, _, _ := f.got(); len(messages) != 0 {
		t.Fatalf("%d messages arrived with nothing to tell", len(messages))
	}
	// A device has been silent for thirty hours.
	s.p.mu.Lock()
	s.p.devices[s.device].LastSeen = now.Add(-30 * time.Hour)
	s.p.done()
	s.p.watchPass(now)
	subject, text := read(1)
	base := s.srv.URL
	if subject != "Updating needs attention: 1 device stopped reporting" || !strings.Contains(text, base+"/?of=state:silent") {
		t.Errorf("the first mail: %q\n%s", subject, text)
	}
	if at, problem := told(); !at.Equal(now) || problem != "" {
		t.Errorf("after it, told until %v with the problem %q", at, problem)
	}
	// Ten minutes on nothing is new, and nothing is sent.
	s.p.watchPass(now.Add(10 * time.Minute))
	read(1)
	// The other device could not check for a day and more: that alone is new.
	later := now.Add(20 * time.Minute)
	s.p.mu.Lock()
	s.p.devices[s.other].UncheckedSince = later.Add(-24*time.Hour - time.Minute)
	s.p.devices[s.other].LastSeen = later
	s.p.done()
	s.p.watchPass(later)
	subject, text = read(2)
	if subject != "Updating needs attention: 1 device could not check for updates" || !strings.Contains(text, "As things stand now, in all: 1 device has stopped reporting, 1 could not check for updates, 0 have an update waiting too long, 0 policies are not doing their work, 0 have a check that does not hold.") {
		t.Errorf("the second mail: %q\n%s", subject, text)
	}
	// The mail server is gone: nothing counts as told, and the page says why.
	f.ln.Close()
	s.p.mu.Lock()
	s.p.devices[s.other].Oldest = later.Add(5*time.Minute - 30*24*time.Hour)
	s.p.done()
	s.p.watchPass(later.Add(10 * time.Minute))
	if at, problem := told(); !at.Equal(later) || problem == "" {
		t.Errorf("with the server gone, told until %v with the problem %q", at, problem)
	}
	if _, page := ann.get("/account"); !strings.Contains(page, "The last message could not be sent:") {
		t.Error("the account page does not say that the last message could not be sent")
	}
	// Unticked, the account is asked nothing more.
	if status, _ := ann.post("/account/alerts", nil); status != http.StatusSeeOther {
		t.Fatalf("unticking: %d", status)
	}
	if _, page := ann.get("/account"); strings.Contains(page, `name="alerts" value="1" checked`) {
		t.Error("the box is still ticked")
	}
}
