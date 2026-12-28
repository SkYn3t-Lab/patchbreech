// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestTheNumbersOfAVersion(t *testing.T) {
	for version, want := range map[string]string{
		"4.14.12-1":                "4.14.12",
		"1:4.14.12-1ubuntu2":       "4.14.12",
		"v2.51.1":                  "2.51.1",
		"9.9p1":                    "9.9",
		"17":                       "17",
		"18-alpine":                "18",
		"7.2.9.arch1-1":            "7.2.9",
		"5e1bcd7a9c10":             "none",
		"a3f9c21d04be":             "none",
		"latest":                   "none",
		"":                         "none",
		"changed 2026-03-02":       "none",
		"sha256:a3f9c21d04be00000": "none",
	} {
		got := "none"
		if n, ok := model.NumbersOf(version); ok {
			got = strings.Join(n, ".")
		}
		if got != want {
			t.Errorf("%q: %s, want %s", version, got, want)
		}
	}
}

func TestWhatIsAboveALimit(t *testing.T) {
	l := model.Limit{Pattern: "siem-agent*", Max: "4.14.10-1", Of: "siem-manager on siem-01"}
	for target, held := range map[string]bool{
		"4.14.9-1": false, "4.14.10-1": false, "4.14.10-7": false, "1:4.14.10-1": false,
		"4.14.12-1": true, "4.15.0": true, "5": true, "a3f9c21d04be": true, "": false,
	} {
		if why := l.Over("Siem-Agent", target); (why != "") != held {
			t.Errorf("%q: %q, want held %v", target, why, held)
		}
	}
	if why := l.Over("curl", "99"); why != "" {
		t.Errorf("another package is held: %s", why)
	}
	l.Max = ""
	if why := l.Over("siem-agent", "4.14.9"); !strings.Contains(why, "not known") {
		t.Errorf("a limit with no version there says %q", why)
	}
}

func TestTheVersionThere(t *testing.T) {
	own := []model.Package{{Kind: "apt", Name: "siem-manager", Version: "4.14.12-1"}, {Kind: "apt", Name: "Siem-Manager", Version: "4.14.9-1"}}
	in := &model.Inside{Containers: []model.InsideContainer{
		{Name: "db", Image: "registry.example.com:5000/postgres"},
		{Name: "manager", Image: "registry.example.com:5000/siem/manager:4.14.10@sha256:00ff", Packages: []model.Package{{Kind: "rpm", Name: "siem-server", Version: "4.14.11-1"}}},
	}}
	for name, want := range map[string]string{"siem-manager": "4.14.9-1", "siem-server": "4.14.11-1", "manager": "4.14.10", "db": "", "nothing": ""} {
		if got := versionThere(name, own, in); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := versionThere("manager", own, nil); got != "" {
		t.Errorf("without containers: %q", got)
	}
}

// siem reports one device whose agent has an update, and one with the
// server it reports to.
func siemReport(t *testing.T, d *holdDevice, name, updates, software string) {
	t.Helper()
	body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"26.12.4","interval":3600,"providers":["apt"],"updates":[` + updates + `]` + software + `}`
	req, _ := http.NewRequest("POST", d.s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+d.id+"."+d.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report of %s: %v %v", name, resp, err)
	}
	resp.Body.Close()
}

func TestAnUpdateWaitsForAnotherDevice(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	web, siem := newHoldDevice(t, s, "web-a"), newHoldDevice(t, s, "siem-01")
	const agent = `{"provider":"apt","name":"siem-agent","current":"4.14.10-1","target":"4.14.12-1"}`
	manager := func(version string) string {
		return `,"software":[{"kind":"apt","name":"siem-manager","version":"` + version + `"}]`
	}
	why := func(d *holdDevice) string {
		t.Helper()
		out := "not pending"
		for _, one := range s.p.Devices() {
			if one.ID == d.id {
				s.p.each([]Device{one}, func(full *Device) {
					for _, u := range full.Report.Updates {
						if u.Name == "siem-agent" {
							out = u.Blocked
						}
					}
				})
			}
		}
		return out
	}
	siemReport(t, web, "web-a", agent, "")
	siemReport(t, siem, "siem-01", agent, manager("4.14.10-1"))

	for want, h := range map[string]model.Hold{
		"Choose the device":      {Pattern: "siem-agent", LimitName: "siem-manager"},
		"Give the name":          {Pattern: "siem-agent", LimitDevice: siem.id},
		"no such device":         {Pattern: "siem-agent", LimitName: "siem-manager", LimitDevice: "0011223344556677"},
		"reports nothing called": {Pattern: "siem-agent", LimitName: "siem-mangler", LimitDevice: siem.id},
	} {
		if err := s.p.SaveHold("ann", h); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", h, err, want)
		}
	}
	if err := s.p.SaveHold("ann", model.Hold{Pattern: "siem-agent", LimitName: "siem-manager", LimitDevice: siem.id}); err != nil {
		t.Fatal(err)
	}
	if got := why(web); !strings.HasPrefix(got, model.HeldMark) || !strings.Contains(got, "siem-manager on siem-01, which is at 4.14.10-1") {
		t.Errorf("the agent of web-a: %q", got)
	}
	// The work it is handed says so as well, in a form that an agent too
	// old to know of limits installs nothing by.
	work := s.p.withHolds(model.Task{DeviceID: web.id, Steps: []model.Step{{Kind: "apply", Select: &model.Selection{Mode: "all", Only: "routine"}}}})
	sel := *work.Steps[0].Select
	if sel.Mode != "all+routine+limits" || len(sel.Limits) != 1 || len(sel.Held) != 0 || len(sel.Exclude) != 0 {
		t.Fatalf("the work: %+v", sel)
	}
	if sel.Narrowing() != "routine" {
		t.Errorf("its narrowing is read as %q", sel.Narrowing())
	}
	pending := []model.Update{
		{Provider: "apt", Name: "siem-agent", Current: "4.14.9-1", Target: "4.14.10-1"},
		{Provider: "apt", Name: "siem-agent", Current: "4.14.9-1", Target: "4.14.13-1"}, // newer since the last report
		{Provider: "apt", Name: "curl", Current: "8.5.0-1", Target: "8.5.0-2"},
	}
	chosen, _, skipped := sel.Pick(pending)
	if len(chosen) != 2 || len(skipped) != 1 || skipped[0].Target != "4.14.13-1" || !strings.Contains(sel.Leaves(skipped[0]), "must not be newer") {
		t.Errorf("chosen %v, left %v", chosen, skipped)
	}
	if _, only, _ := strings.Cut(sel.Mode, "+"); model.ImpactAllowed(only, model.ImpactOf(pending[2])) {
		t.Error("an agent that does not know of limits would install")
	}

	// A report without its list of software leaves the limit as it was, and
	// a portal that starts again does not forget it.
	siemReport(t, siem, "siem-01", agent, "")
	if got := why(web); !strings.Contains(got, "4.14.10-1") {
		t.Errorf("after a report without software: %q", got)
	}
	siemReport(t, siem, "siem-01", "", manager("4.14.12-1"))
	if got := why(web); got != "" {
		t.Errorf("the server is at 4.14.12 and the agent is held: %q", got)
	}
	siemReport(t, siem, "siem-01", "", `,"software":[{"kind":"apt","name":"curl","version":"8.5.0-1"}]`)
	if got := why(web); !strings.Contains(got, "not known") {
		t.Errorf("the server is gone: %q", got)
	}
}

// The first device of a name can lead the others: a limit is never on the
// thing it is read from.
func TestALimitIsNotOnWhatItIsReadFrom(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	first, rest := newHoldDevice(t, s, "first"), newHoldDevice(t, s, "rest")
	siemReport(t, first, "first", `{"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.6.0-1"}`, `,"software":[{"kind":"apt","name":"curl","version":"8.5.0-1"}]`)
	siemReport(t, rest, "rest", `{"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.6.0-1"}`, "")
	if err := s.p.SaveHold("ann", model.Hold{Pattern: "curl", LimitName: "curl", LimitDevice: first.id}); err != nil {
		t.Fatal(err)
	}
	for id, held := range map[string]bool{first.id: false, rest.id: true} {
		for _, one := range s.p.Devices() {
			if one.ID == id {
				s.p.each([]Device{one}, func(full *Device) {
					if got := full.Report.Updates[0].Blocked != ""; got != held {
						t.Errorf("%s: held %v, want %v", full.Name, got, held)
					}
				})
			}
		}
	}
}

func TestTheHeldPageShowsALimit(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	siem := newHoldDevice(t, s, "siem-01")
	siemReport(t, siem, "siem-01", "", `,"software":[{"kind":"apt","name":"siem-manager","version":"4.14.10-1"}]`)
	admin := s.account("the-admin", "admin")
	if code, page := admin.post("/settings/held", url.Values{"pattern": {"siem-agent"}, "limit_name": {"siem-mangler"}, "limit_device": {siem.id}}); code != 400 || !strings.Contains(page, `value="siem-mangler"`) || !strings.Contains(page, `<option value="`+siem.id+`" selected>`) {
		t.Errorf("a name that is not there: %d, or what was typed is gone", code)
	}
	admin.post("/settings/held", url.Values{"pattern": {"siem-agent"}, "limit_name": {"siem-manager"}, "limit_device": {siem.id}})
	_, page := admin.get("/held")
	for _, want := range []string{"never newer than", "siem-manager", "siem-01", "4.14.10-1"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
}
