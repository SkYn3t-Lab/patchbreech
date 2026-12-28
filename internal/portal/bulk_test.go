// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The Devices page works on many devices at once: the ones ticked, or all
// that its search and tag leave. Each button asks for its own permission,
// and nothing reaches a device whose access has ended.
func TestTheDevicesPageWorksOnMany(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("rack-%02d", i)
		tok, _ := s.p.NewEnrollToken()
		id, _, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	for _, name := range []string{"site:berlin", "ring:canary"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.Revoke("test", ids["rack-11"]); err != nil {
		t.Fatal(err)
	}
	tags := func(name string) string {
		for _, d := range s.p.Devices() {
			if d.ID == ids[name] {
				return strings.Join(d.ManualTags, " ")
			}
		}
		return "no such device"
	}
	jobs := func() []Job {
		_, _, _, _, _ = s.p.snapshot()
		s.p.mu.Lock()
		defer s.p.mu.Unlock()
		var out []Job
		for _, j := range s.p.jobs {
			out = append(out, *j)
		}
		return out
	}
	before := len(jobs())
	admin := s.account("the-admin", "admin")

	// A new site has devices of its own beside these twelve.
	own := len(s.p.Devices()) - 12
	_, page := admin.get("/")
	if n := strings.Count(page, `<input form="devicesdo" type="checkbox" name="device"`); n != 11+own || strings.Contains(page, `aria-label="Choose rack-11"`) || !strings.Contains(page, `value="check">Check ticked for updates</button>`) || strings.Contains(page, " checked>") {
		t.Errorf("the page offers %d devices to tick, none of them one whose access ended, and none ticked", n)
	}
	if _, page := admin.get("/?q=rack-0&tick=all"); strings.Count(page, `aria-label="Choose rack-0`) != 10 || strings.Count(page, " checked>") != 10 || !strings.Contains(page, "All 10 that match, not only the ones ticked") {
		t.Error("Tick all shown does not tick the ten devices the search leaves, or the page does not offer all that match")
	}

	// A tag put on the ticked devices, and on nothing else.
	if status, body := admin.post("/devices/do", url.Values{"do": {"tag-on"}, "name": {"site:berlin"}, "device": {ids["rack-01"], ids["rack-02"], ids["rack-11"], "no-such-device"}}); status != 303 {
		t.Fatalf("putting a tag on ticked devices: %d %s", status, body)
	}
	if tags("rack-01") != "site:berlin" || tags("rack-02") != "site:berlin" || tags("rack-03") != "" || tags("rack-11") != "" {
		t.Errorf("after tagging two devices: %q %q %q, and the one whose access ended %q", tags("rack-01"), tags("rack-02"), tags("rack-03"), tags("rack-11"))
	}
	// On all that match a search, with a tag the device already has kept.
	if status, _ := admin.post("/devices/do", url.Values{"do": {"tag-on"}, "name": {"ring:canary"}, "every": {"1"}, "q": {"rack-0"}}); status != 303 {
		t.Fatalf("putting a tag on all that match: %d", status)
	}
	if tags("rack-01") != "ring:canary site:berlin" || tags("rack-09") != "ring:canary" || tags("rack-10") != "" {
		t.Errorf("after tagging all that match rack-0: %q %q %q", tags("rack-01"), tags("rack-09"), tags("rack-10"))
	}
	if status, _ := admin.post("/devices/do", url.Values{"do": {"tag-off"}, "name": {"ring:canary"}, "every": {"1"}, "tag": {"site:berlin"}}); status != 303 || tags("rack-01") != "site:berlin" || tags("rack-09") != "ring:canary" {
		t.Errorf("taking a tag off the devices of another tag: %d, %q %q", status, tags("rack-01"), tags("rack-09"))
	}
	_, record := admin.get("/activity?q=the+tag")
	for _, line := range []string{"Put the tag site:berlin on 2 devices", "Put the tag ring:canary on 10 devices", "Took the tag ring:canary off 2 devices"} {
		if !strings.Contains(record, line) {
			t.Errorf("the activity record does not say %q", line)
		}
	}
	for what, form := range map[string]url.Values{
		"nothing ticked":            {"do": {"tag-on"}, "name": {"site:berlin"}},
		"a tag that is not one":     {"do": {"tag-on"}, "name": {"no-such-tag"}, "device": {ids["rack-10"]}},
		"a tag made by a rule":      {"do": {"tag-on"}, "name": {"linux"}, "device": {ids["rack-10"]}},
		"no tag named":              {"do": {"tag-off"}, "device": {ids["rack-10"]}},
		"something the page cannot": {"do": {"revoke"}, "device": {ids["rack-10"]}},
		"only an ended device":      {"do": {"check"}, "device": {ids["rack-11"]}},
	} {
		if status, _ := admin.post("/devices/do", form); status != 400 {
			t.Errorf("%s was answered %d and should be refused with 400", what, status)
		}
	}
	if tags("rack-10") != "" || len(jobs()) != before {
		t.Errorf("a refused request changed something: %q, %d jobs", tags("rack-10"), len(jobs())-before)
	}

	// A check for updates is one job, for the ticked devices.
	if status, _ := admin.post("/devices/do", url.Values{"do": {"check"}, "device": {ids["rack-04"], ids["rack-05"], ids["rack-04"]}}); status != 303 {
		t.Fatalf("checking ticked devices: %d", status)
	}
	made := jobs()
	if len(made) != before+1 {
		t.Fatalf("a check of two devices made %d jobs", len(made)-before)
	}
	var check Job
	for _, j := range made {
		if j.Title == "Check 2 devices for updates" {
			check = j
		}
	}
	if len(check.Devices) != 2 || len(check.Pre) != 1 || check.Pre[0].Kind != "refresh" || check.Select.Mode != "none" || check.Reboot != "never" {
		t.Errorf("the job a check of two devices made: %+v", check)
	}
	// All the devices of one tag are aimed at by the tag.
	if status, _ := admin.post("/devices/do", url.Values{"do": {"check"}, "every": {"1"}, "tag": {"site:berlin"}}); status != 303 {
		t.Fatalf("checking every device of a tag: %d", status)
	}
	byTag := false
	for _, j := range jobs() {
		byTag = byTag || j.Title == "Check every device tagged site:berlin for updates" && len(j.Devices) == 0 && len(j.Tags) == 1 && j.Tags[0] == "site:berlin"
	}
	if !byTag {
		t.Error("a check of every device of a tag is not a job aimed at the tag")
	}
	// A job for the ticked: the form, with them in it, and nothing saved.
	count := len(jobs())
	status, form := admin.post("/devices/do", url.Values{"do": {"plan"}, "device": {ids["rack-06"], ids["rack-07"]}})
	if status != 200 || len(jobs()) != count || !strings.Contains(form, `action="/jobs"`) ||
		!strings.Contains(form, `name="device" value="`+ids["rack-06"]+`" checked`) || !strings.Contains(form, `name="device" value="`+ids["rack-07"]+`" checked`) ||
		strings.Contains(form, `name="device" value="`+ids["rack-08"]+`" checked`) {
		t.Errorf("a job for two ticked devices: %d, %d jobs saved, and the form has them ticked: %v", status, len(jobs())-count, strings.Contains(form, `value="`+ids["rack-06"]+`" checked`))
	}

	// A role that only reads is offered nothing and can do nothing.
	viewer := s.account("vera", "viewer")
	if _, page := viewer.get("/"); strings.Contains(page, "devicesdo") || strings.Contains(page, `aria-label="Choose `) {
		t.Error("a role that only reads is offered tick boxes or buttons on the Devices page")
	}
	for _, do := range []string{"check", "plan", "tag-on", "tag-off"} {
		if status, _ := viewer.post("/devices/do", url.Values{"do": {do}, "name": {"site:berlin"}, "device": {ids["rack-10"]}}); status != 403 {
			t.Errorf("a role that only reads asked for %s and was answered %d", do, status)
		}
	}
	if tags("rack-10") != "" || len(jobs()) != count {
		t.Error("a role that only reads changed something")
	}
}

// More devices than one piece of work names are refused, with what to do
// instead, unless they are all the devices of one tag.
func TestWorkOnManyDevicesHasAnEnd(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for i := 0; i < bulkMost+1; i++ {
		tok, _ := s.p.NewEnrollToken()
		if _, _, err := s.p.Enroll(tok, fmt.Sprintf("node-%04d", i)); err != nil {
			t.Fatal(err)
		}
	}
	admin := s.account("the-admin", "admin")
	status, body := admin.post("/devices/do", url.Values{"do": {"check"}, "every": {"1"}})
	if status != 400 || !strings.Contains(body, fmt.Sprintf("That is %d devices, and this works on %d at a time.", len(s.p.Devices()), bulkMost)) || !strings.Contains(body, "aim a job at a tag") {
		t.Errorf("a check of more devices than it names: %d %s", status, body)
	}
	if status, _ := admin.post("/devices/do", url.Values{"do": {"check"}, "every": {"1"}, "q": {"node-000"}}); status != 303 {
		t.Errorf("a check of the ten a search leaves: %d", status)
	}
}
