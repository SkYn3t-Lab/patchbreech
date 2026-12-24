// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// holdDevice is a device of a site with two updates pending, and what its
// agent signs its requests with.
type holdDevice struct {
	s          *site
	id, secret string
}

func newHoldDevice(t *testing.T, s *site, name string) *holdDevice {
	t.Helper()
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, name)
	if err != nil {
		t.Fatal(err)
	}
	d := &holdDevice{s, id, secret}
	d.report(t, name)
	return d
}

func (d *holdDevice) report(t *testing.T, name string) {
	t.Helper()
	body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"26.12.3","interval":3600,"providers":["apt"],"updates":[
		{"provider":"apt","name":"linux-image-generic","current":"6.8.0-1","target":"6.8.0-2","security":true},
		{"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2"},
		{"provider":"apt","name":"linux-tools","current":"1","target":"2","blocked":"kept back"}]}`
	req, _ := http.NewRequest("POST", d.s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+d.id+"."+d.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report of %s: %v %v", name, resp, err)
	}
	resp.Body.Close()
}

// blocked is why each pending update of the device is not installed.
func (d *holdDevice) blocked(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, one := range d.s.p.Devices() {
		if one.ID != d.id {
			continue
		}
		d.s.p.each([]Device{one}, func(full *Device) {
			for _, u := range full.Report.Updates {
				out[u.Name] = u.Blocked
			}
		})
	}
	if len(out) != 3 {
		t.Fatalf("the device has %v", out)
	}
	return out
}

func TestAHeldUpdateIsMarkedAndLetGo(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	web, db := newHoldDevice(t, s, "web-a"), newHoldDevice(t, s, "db-a")
	for _, name := range []string{"site:web", "site:spare"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	held := func(d *holdDevice) bool {
		return strings.HasPrefix(d.blocked(t)["linux-image-generic"], model.HeldMark)
	}
	want := func(when string, webHeld, dbHeld bool) {
		t.Helper()
		if a, b := held(web), held(db); a != webHeld || b != dbHeld {
			t.Errorf("%s: held on web %v and on db %v, want %v and %v", when, a, b, webHeld, dbHeld)
		}
		if b := web.blocked(t); b["curl"] != "" || b["linux-tools"] != "kept back" {
			t.Errorf("%s: another update was touched: %v", when, b)
		}
	}
	if err := s.p.SaveHold("ann", model.Hold{Pattern: "Linux-*", Tag: "site:web", Why: "breaks the printer"}); err != nil {
		t.Fatal(err)
	}
	want("nobody has the tag", false, false)
	if err := s.p.SetDeviceTags("ann", web.id, []string{"site:web"}); err != nil {
		t.Fatal(err)
	}
	want("one device has the tag", true, false)
	if why := web.blocked(t)["linux-image-generic"]; !strings.Contains(why, "Linux-*") || !strings.Contains(why, "breaks the printer") {
		t.Errorf("it is held because %q", why)
	}
	web.report(t, "web-a")
	want("after a new report", true, false)
	if err := s.p.DeleteTag("ann", "site:web"); err == nil {
		t.Error("the tag a hold goes by was deleted")
	}
	if err := s.p.DeleteTag("ann", "site:spare"); err != nil {
		t.Error(err)
	}
	if err := s.p.SetDeviceTags("ann", web.id, nil); err != nil {
		t.Fatal(err)
	}
	want("the tag is taken off", false, false)
	if err := s.p.SaveHold("ann", model.Hold{Pattern: "linux-image-generic", Device: db.id}); err != nil {
		t.Fatal(err)
	}
	want("held on one device", false, true)
	if err := s.p.SaveHold("ann", model.Hold{Pattern: "linux-*"}); err != nil {
		t.Fatal(err)
	}
	want("held everywhere", true, true)
	for _, h := range append([]model.Hold(nil), s.p.Holds...) {
		if err := s.p.DeleteHold("ann", h.ID); err != nil {
			t.Fatal(err)
		}
	}
	want("nothing is held", false, false)
}

// Work is handed out with what is held, however it chooses and whenever it
// was queued, and an agent leaves those.
func TestWorkIsHandedOutWithWhatIsHeld(t *testing.T) {
	defer logs.Reset()
	pending := []model.Update{{Provider: "apt", Name: "linux-image-generic", Target: "2", Security: true}, {Provider: "apt", Name: "curl", Target: "2", Security: true}}
	for _, sel := range []model.Selection{
		{Mode: "all"}, {Mode: "security", Only: "no-hands"}, {Mode: "match", Match: "*"},
		{Mode: "manual", Items: []model.Item{{Provider: "apt", Name: "linux-image-generic"}, {Provider: "apt", Name: "curl"}}},
	} {
		s := newSite(t)
		d := newHoldDevice(t, s, "web-a")
		j := &Job{Title: "Install", Devices: []string{d.id}, When: "now", Reboot: "never", Enabled: true, Select: sel}
		if err := s.p.SaveJob("ann", j); err != nil {
			t.Fatal(err)
		}
		s.p.tick(time.Now())
		// Held after it was queued, before the agent asks.
		if err := s.p.SaveHold("ann", model.Hold{Pattern: "linux-*"}); err != nil {
			t.Fatal(err)
		}
		work, err := s.p.Poll(d.id, d.secret, model.Caps{Root: true})
		if err != nil || len(work) != 1 {
			t.Fatalf("%s: handed %v, %v", sel.Mode, work, err)
		}
		var got *model.Selection
		for _, step := range work[0].Steps {
			if step.Select != nil {
				got = step.Select
			}
		}
		if got == nil {
			t.Fatalf("%s: nothing to install was handed out", sel.Mode)
		}
		chosen, _, skipped := got.Pick(pending)
		if len(chosen) != 1 || chosen[0].Name != "curl" || len(skipped) != 1 {
			t.Errorf("%s: an agent installs %v and leaves %v", sel.Mode, names(chosen), names(skipped))
		} else if why := got.Leaves(skipped[0]); !strings.HasPrefix(why, "Held on the portal") {
			t.Errorf("%s: it says %q", sel.Mode, why)
		}
		// One from before holds goes by the names a policy leaves, and one
		// from before those does not know the mode.
		older := *got
		older.Held = nil
		if chosen, _, _ := older.Pick(pending); len(chosen) != 1 {
			t.Errorf("%s: an older agent installs %v", sel.Mode, names(chosen))
		}
		if !strings.Contains(got.Mode, "+") {
			t.Errorf("%s: the oldest agents would know the mode %q", sel.Mode, got.Mode)
		}
		for _, task := range s.p.tasks {
			for _, step := range task.Steps {
				if step.Select != nil && len(step.Select.Held) > 0 {
					t.Errorf("%s: what is held was written into the kept work", sel.Mode)
				}
			}
		}
	}
}

// A job that asks for one update alone still says what is held, because
// what is left out is what an agent keeps from coming in with it.
func TestWhatIsHeldIsLeftOutOfAJobThatDoesNotNameIt(t *testing.T) {
	sel := model.Selection{Mode: "manual", Items: []model.Item{{Provider: "apt", Name: "curl"}}}.Holding([]model.Hold{{Pattern: "linux-*"}})
	chosen, _, skipped := sel.Pick([]model.Update{{Provider: "apt", Name: "linux-image-generic", Target: "2"}, {Provider: "apt", Name: "curl", Target: "2"}, {Provider: "apt", Name: "wget", Target: "2"}})
	if strings.Join(names(chosen), " ") != "curl" || strings.Join(names(skipped), " ") != "linux-image-generic" {
		t.Errorf("chosen %v, left out %v", names(chosen), names(skipped))
	}
}

func TestWhatCannotBeHeld(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	d := newHoldDevice(t, s, "web-a")
	if err := s.p.SaveHold("ann", model.Hold{Pattern: "curl", Tag: "linux"}); err != nil {
		t.Errorf("a tag by the system: %v", err)
	}
	for _, c := range []struct {
		h    model.Hold
		says string
	}{
		{model.Hold{}, "Give the name"},
		{model.Hold{Pattern: "[a"}, "not a pattern that can be read"},
		{model.Hold{Pattern: "curl", Tag: "linux"}, "held there already"},
		{model.Hold{Pattern: "curl", Tag: "nowhere"}, "no tag called"},
		{model.Hold{Pattern: "curl", Tag: "security-pending"}, "because of what is pending"},
		{model.Hold{Pattern: "curl", Tag: "linux", Device: d.id}, "not both"},
		{model.Hold{Pattern: "curl", Device: "nobody"}, "no such device"},
	} {
		if err := s.p.SaveHold("ann", c.h); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v: %v, want %q", c.h, err, c.says)
		}
	}
}

func TestTheHeldPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	newHoldDevice(t, s, "web-a")
	admin, viewer := s.account("the-admin", "admin"), s.account("the-viewer", "viewer")
	if code, page := admin.get("/held"); code != 200 || !strings.Contains(page, "Nothing is held.") {
		t.Errorf("empty: %d", code)
	}
	if code, _ := admin.post("/settings/held", url.Values{"pattern": {"linux-*"}, "why": {"<b>kernel</b>"}}); code != 303 && code != 200 {
		t.Errorf("a hold is made: %d", code)
	}
	_, page := viewer.get("/held")
	for _, want := range []string{"linux-*", "every device", "&lt;b&gt;kernel&lt;/b&gt;", "on 1 device"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if strings.Contains(page, `action="/settings/held`) {
		t.Error("a viewer is offered what they may not do")
	}
	if code, _ := viewer.post("/settings/held", url.Values{"pattern": {"curl"}}); code != 403 {
		t.Errorf("a viewer makes a hold: %d", code)
	}
	if _, page := admin.get("/not-covered"); !strings.Contains(page, model.HeldMark) {
		t.Error("the Not covered page does not say that it is held")
	}
}
