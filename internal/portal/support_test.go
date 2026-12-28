// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The devices of the End of support page, on a day that does not move:
// what ended first, the longest ago first, then what ends soon, then the
// rest; a device whose access has ended is not among them.
func TestSupportOfEveryDevice(t *testing.T) {
	// 137 days before Ubuntu 22.04's ordinary support ends.
	today := time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)
	device := func(name, id, version, system string) Device {
		d := Device{ID: name, Name: name}
		if id != "" || system != "" {
			d.Report = &model.Report{Asset: &model.Asset{SystemID: id, Version: version, System: system}}
		}
		return d
	}
	gone := device("gone", "ubuntu", "16.04", "Ubuntu 16.04 LTS")
	gone.Revoked = true
	silent := Device{ID: "silent", Name: "silent"}
	rows, counts := supportOf([]Device{
		device("noble", "ubuntu", "24.04", "Ubuntu 24.04.4 LTS"),
		device("focal", "ubuntu", "20.04", "Ubuntu 20.04.6 LTS"),
		device("bionic", "ubuntu", "18.04", "Ubuntu 18.04.6 LTS"),
		device("jammy", "ubuntu", "22.04", "Ubuntu 22.04.5 LTS"),
		device("arch", "arch", "", "Arch Linux"),
		device("odd", "plan9", "4", "Plan 9"),
		device("future", "ubuntu", "99.04", "Ubuntu 99.04"),
		silent, gone,
	}, today)
	var order []string
	for _, r := range rows {
		order = append(order, r.Name+"="+r.State)
	}
	want := "bionic=ended focal=ended jammy=ending future=unknown odd=unknown silent=unknown noble=supported arch=rolling"
	if got := strings.Join(order, " "); got != want {
		t.Errorf("the devices in order:\n  %s\nwant\n  %s", got, want)
	}
	if counts[support.Ended] != 2 || counts[support.Ending] != 1 || counts[support.Unknown] != 3 || counts[support.Supported] != 1 || counts[support.Rolling] != 1 {
		t.Errorf("the counts by state: %v", counts)
	}
	for _, r := range rows {
		switch r.Name {
		case "bionic":
			if r.EndsOn != "31 May 2023" || r.Days >= 0 || r.ExtendedOn != "26 April 2028" || !r.ExtendedOpen || r.System != "Ubuntu 18.04 LTS" || r.Reported != "Ubuntu 18.04.6 LTS" || r.ReadOn == "" {
				t.Errorf("a release whose support ended and whose longer support runs: %+v", r)
			}
		case "jammy":
			if r.EndsOn != "1 June 2027" || r.Days != 137 {
				t.Errorf("a release that ends within the warning: %+v", r)
			}
		case "silent":
			if r.Reported != "" || !strings.Contains(r.Text, "has not reported which system it runs") {
				t.Errorf("a device that reported nothing: %+v", r)
			}
		case "future":
			if !strings.Contains(r.Text, "is not a release of Ubuntu") || r.EndsOn != "" {
				t.Errorf("a release the table does not hold is guessed at: %+v", r)
			}
		}
	}
	if got := supportMatching(rows, support.Ended, ""); len(got) != 2 {
		t.Errorf("narrowed to what ended there are %d", len(got))
	}
	if got := supportMatching(rows, "", "20.04"); len(got) != 1 || got[0].Name != "focal" {
		t.Errorf("a search by a version finds %d", len(got))
	}
	if got := supportMatching(rows, support.Rolling, "ubuntu"); len(got) != 0 {
		t.Errorf("a state and a search that nothing has both of find %d", len(got))
	}
}

// The page, its chips, its spreadsheet, its place in the menu, and who it
// is for: whoever reads the inventory.
func TestTheEndOfSupportPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	report := func(name, asset string) string {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"0.40.0","interval":3600,"providers":["apt"],"updates":[]` + asset + `}`
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
		return id
	}
	asset := func(id, version, system string) string {
		return fmt.Sprintf(`,"asset":{"system_id":%q,"version":%q,"system":%q}`, id, version, system)
	}
	old := report("old-01", asset("ubuntu", "18.04", "Ubuntu 18.04.6 LTS"))
	report("old-02", asset("ubuntu", "16.04", "Ubuntu 16.04.7 LTS"))
	report("roll-01", asset("arch", "", "Arch Linux"))
	report("odd-01", asset("plan9", "4", "Plan 9"))
	report("bare-01", "")
	v := s.account("the-viewer", "viewer")
	mine := func(page string) int {
		return strings.Count(page, `<a href="/devices/`+old+`">old-01</a>`) + strings.Count(page, ">old-02</a>") + strings.Count(page, ">roll-01</a>") + strings.Count(page, ">odd-01</a>") + strings.Count(page, ">bare-01</a>")
	}
	status, page := v.get("/support")
	if status != 200 || mine(page) != 5 || !strings.Contains(page, `<a href="/support"`) || !strings.Contains(page, ">End of support</a>") {
		t.Fatalf("the page shows %d of the five devices: %d", mine(page), status)
	}
	if strings.Index(page, ">old-02</a>") > strings.Index(page, ">old-01</a>") || strings.Index(page, ">old-01</a>") > strings.Index(page, ">roll-01</a>") {
		t.Error("what ended longest ago is not first, or what ended is not before a rolling system")
	}
	for _, want := range []string{
		`<span class="label danger">ended</span>`, `31 May 2023`, `Ubuntu 18.04 LTS`, `reports Ubuntu 18.04.6 LTS`,
		`Expanded Security Maintenance, which comes with Ubuntu Pro, until 26 April 2028`, `, which has passed`,
		`<span class="label">rolling</span>`, `never, while it is kept up to date`, `<span class="label">not known</span>`,
		`source/distro-info-data/plain/ubuntu.csv" rel="noreferrer noopener">the publisher</a>`,
		`<a class="chip" href="/support?state=ended">support has ended <span class="count">2</span></a>`,
		`<a class="chip" href="/support?state=rolling">rolling <span class="count">1</span></a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if _, ended := v.get("/support?state=ended"); mine(ended) != 2 || !strings.Contains(ended, `<a class="chip on" href="/support?state=ended">`) {
		t.Errorf("narrowed to what ended, the page shows %d", mine(ended))
	}
	if _, found := v.get("/support?q=ARCH"); mine(found) != 1 {
		t.Errorf("a search by a system finds %d", mine(found))
	}
	if _, none := v.get("/support?state=nonsense"); mine(none) != 5 || strings.Contains(none, "nonsense") {
		t.Error("a state that is not one narrows the page, or is echoed on it")
	}
	_, sheet := v.get("/support.csv?state=ended")
	if strings.Count(sheet, "\n") != 3 || !strings.Contains(sheet, "old-01,Ubuntu 18.04.6 LTS,Ubuntu 18.04 LTS,support has ended,2023-05-31,-") || !strings.Contains(sheet, ",2028-04-26,") {
		t.Errorf("the spreadsheet of what ended: %s", text.Clip(sheet, 600))
	}
	// The Dashboard counts them, and its count leads here.
	if _, overview := v.get("/dashboard"); !strings.Contains(overview, `<a class="tile danger" href="/support?state=ended"><strong>2</strong><span>on a system past its end of support</span></a>`) {
		t.Error("the Dashboard page does not count the two devices on a system past its end of support, or does not lead to them")
	}
	// A role without the Inventory has no such page and no such entry.
	if err := s.p.SaveRole(builtIn, true, "narrow", "", map[string]string{areaDevices: levelRead, areaKeys: levelWrite}); err != nil {
		t.Fatal(err)
	}
	n := s.account("nina", "narrow")
	if status, _ := n.get("/support"); status != 403 {
		t.Errorf("a role without the Inventory reading the page: %d", status)
	}
	if status, _ := n.get("/support.csv"); status != 403 {
		t.Errorf("a role without the Inventory downloading its spreadsheet: %d", status)
	}
	if _, page := n.get("/"); strings.Contains(page, `href="/support"`) {
		t.Error("a role without the Inventory has the page in its menu")
	}
}
