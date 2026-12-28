// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestNothingUnsavedStaysInMemory makes every kind of change a portal makes
// while its store refuses to write, and proves after each that the portal
// holds exactly what it held before: a change that was not saved is shown
// to nobody, not even until the database answers again.
func TestNothingUnsavedStaysInMemory(t *testing.T) {
	p, st := brittlePortal(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Something of everything, saved.
	token, err := p.NewEnrollToken()
	must(err)
	id, secret, err := p.Enroll(token, "web-01")
	must(err)
	other, err := p.NewEnrollToken()
	must(err)
	report := func(agent string) *model.Report {
		return &model.Report{Hostname: "web-01", OS: "linux", Arch: "amd64", Agent: agent, Providers: []string{"apt"},
			Updates:  []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true}},
			Software: []model.Package{{Kind: "apt", Name: "curl", Version: "1"}},
			Targets:  []model.TargetReport{{Name: "switch", Report: model.Report{OS: "linux"}}}}
	}
	must(p.Accept(id, secret, report("a")))
	must(p.SaveTag("ann", Tag{Name: "canary"}))
	must(p.SaveTag("ann", Tag{Name: "spare"}))
	script, err := p.SaveScript("ann", "", "drain", "sh", "true")
	must(err)
	must(p.SaveJob("ann", &Job{Title: "Queued", Devices: []string{id}, Select: model.Selection{Mode: "all"}, When: "now", Reboot: "never", Enabled: true}))
	must(p.SaveJob("ann", &Job{Title: "Later", Devices: []string{id}, When: "once", At: time.Now().Add(time.Hour), Reboot: "never", Enabled: true}))
	must(p.SaveJob("ann", &Job{Title: "Taken", Tags: []string{"linux"}, When: "now", Reboot: "never", Rollout: "serial", Enabled: true}))
	must(p.SaveRole("administrator", true, "helper", "", map[string]string{areaDevices: levelRead}))
	must(p.AddAccount("administrator", "erin", "admin", "erin-password-123", "erin@example.net"))
	must(p.AddAccount("administrator", "vera", "viewer", "vera-password-123", ""))
	_, err = p.NewAPIKey("erin", "a key", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
	must(err)
	p.mu.Lock()
	p.sessions["one"] = &session{CSRF: "c", Expires: time.Now().Add(time.Hour), User: "erin"}
	p.saveSessions()
	p.done()
	taken, err := p.Poll(id, secret, model.Caps{Root: true})
	must(err)
	if len(taken) != 1 {
		t.Fatal("no run was handed out")
	}
	var later, queued, waiting string
	p.mu.Lock()
	for _, j := range p.jobs {
		switch j.Title {
		case "Later":
			later = j.ID
		case "Queued":
			queued = j.ID
		}
	}
	for _, task := range p.tasks {
		if task.State == "queued" || task.State == "held" {
			waiting = task.ID
		}
	}
	p.mu.Unlock()
	if later == "" || queued == "" || waiting == "" {
		t.Fatal("the portal is not set up as this test needs")
	}

	held := func() string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return canon(t, []any{core{p.Admin, p.Tokens, p.Seeded, p.SeededTags, p.Settings, p.Rules, p.Providers, p.Holds, p.PackageChecks, p.Programs, p.Webhooks, p.Provisioners, p.Goals}, p.devices, p.scripts, p.jobs, p.tasks, p.tags, p.roles, p.accounts, p.sessions, p.events})
	}
	before := held()
	st.set(true)
	changes := map[string]func(){
		"a tag is made":  func() { p.SaveTag("ann", Tag{Name: "lost"}) },
		"a role is made": func() { p.SaveRole("administrator", true, "lost", "", map[string]string{areaDevices: levelRead}) },
		"a role is changed": func() {
			p.SaveRole("administrator", false, "helper", "more", map[string]string{areaDevices: levelWrite})
		},
		"a role is deleted":          func() { p.DeleteRole("administrator", "helper", "") },
		"a tag is deleted":           func() { p.DeleteTag("ann", "spare") },
		"a script is made":           func() { p.SaveScript("ann", "", "new", "sh", "true") },
		"a script is changed":        func() { p.SaveScript("ann", script, "drain", "sh", "false") },
		"a script is deleted":        func() { p.DeleteScript("ann", script) },
		"a device is given tags":     func() { p.SetDeviceTags("ann", id, []string{"canary"}) },
		"a device's access is ended": func() { p.Revoke("ann", id) },
		"a job is made and starts": func() {
			p.SaveJob("ann", &Job{Title: "New", Devices: []string{id}, When: "now", Reboot: "never", Enabled: true})
		},
		"a job is started by hand":     func() { p.JobAction("ann", later, "run") },
		"a job is disabled":            func() { p.JobAction("ann", later, "disable") },
		"a job is copied":              func() { p.JobAction("ann", later, "clone") },
		"a job is deleted":             func() { p.JobAction("ann", queued, "delete") },
		"a waiting run is canceled":    func() { p.CancelTask("ann", waiting) },
		"a token for a device is made": func() { p.NewEnrollToken() },
		"a device enrolls":             func() { p.Enroll(other, "new-device") },
		"a device reports":             func() { p.Accept(id, secret, report("b")) },
		"a device asks for work":       func() { p.Poll(id, secret, model.Caps{Root: true, Scripts: true}) },
		"a device finishes a run":      func() { p.Finish(id, secret, taken[0].ID, "done", []model.StepResult{{Kind: "scan", Status: "ok"}}) },
		"an account is made":           func() { p.AddAccount("administrator", "new", "viewer", "some-password-123", "") },
		"an account's role is changed": func() { p.ChangeAccount("administrator", "vera", "role", "operator") },
		"an account is deleted":        func() { p.ChangeAccount("administrator", "vera", "delete", "") },
		"an account's name is changed": func() { p.SetProfile("erin", "Erin O", "light") },
		"an API key is made": func() {
			p.NewAPIKey("erin", "another", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
		},
		"a second factor is begun":      func() { p.StartSecondFactor("vera") },
		"settings are changed":          func() { p.ChangeSettings("erin", map[string]string{"log_days": "14", "agent_log_level": "debug"}) },
		"other browsers are signed out": func() { p.SignOutOthers("erin", &session{}) },
		"somebody signs in": func() {
			p.mu.Lock()
			defer p.done()
			p.sessions["two"] = &session{CSRF: "d", Expires: time.Now().Add(time.Hour), User: "vera"}
			p.note("vera", "Signed in")
			p.saveSessions()
		},
	}
	for name, change := range changes {
		refused := !p.saved(change)
		if !refused {
			t.Errorf("%s: the change was not refused, so this test proved nothing about it", name)
		}
		if after := held(); after != before {
			t.Errorf("%s: it could not be saved, and the portal holds it all the same", name)
			same(t, name, held(), before)
			before = after
		}
	}
	// And with the store back, the same changes are made and stay.
	st.set(false)
	st.mu.Lock()
	st.stale = false
	st.mu.Unlock()
	if !p.saved(func() { p.SaveTag("ann", Tag{Name: "kept"}) }) {
		t.Fatal("a change with the store back was refused")
	}
	if held() == before {
		t.Error("a change that was saved is not held")
	}
}
