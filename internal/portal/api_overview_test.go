// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The API's overview counts as the Dashboard page does: a device that has
// stopped reporting is counted as that alone, so reporting, not reporting
// and waiting for a first report are every device, and nothing its last
// report said is in a count of what is pending, whichever way the pending
// updates are counted.
func TestTheAPIsOverviewCountsOnlyDevicesReportingNow(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for _, name := range []string{"web-01", "web-02", "db-01"} {
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		updates := []model.Update{
			{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2034-0001"}},
			{Provider: "apt", Name: "linux-image-generic", Current: "1", Target: "2"},
			{Provider: "snap", Name: "core22", Current: "1", Target: "2"},
		}
		if name == "db-01" {
			continue // enrolled, and waits for its first report
		}
		if err := s.p.Accept(id, secret, &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt", "snap"}, Updates: updates, RebootRequired: name == "web-02"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.SaveTag("test", Tag{Name: "site:one"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web-01", "web-02", "db-01"} {
		if err := s.p.SetDeviceTags("test", ids[name], []string{"site:one"}); err != nil {
			t.Fatal(err)
		}
	}
	s.account("alex", "admin")
	grants := map[string]string{areaOverview: levelRead}
	every, err := s.p.NewAPIKey("alex", "every device", "", KeyScope{Grants: grants, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	some, err := s.p.NewAPIKey("alex", "one site", "", KeyScope{Grants: grants, Devices: devicesTagged, Tags: []string{"site:one"}})
	if err != nil {
		t.Fatal(err)
	}
	type counts struct {
		Devices      int            `json:"devices"`
		Reporting    *int           `json:"reporting"`
		Waiting      *int           `json:"waiting_for_a_first_report"`
		NotReporting int            `json:"not_reporting"`
		UpToDate     int            `json:"up_to_date"`
		Pending      int            `json:"with_updates_pending"`
		Security     int            `json:"with_security_fixes_pending"`
		Restart      int            `json:"needing_a_restart"`
		Updates      int            `json:"updates_pending"`
		ByKind       map[string]int `json:"pending_by_kind"`
		ByTakes      map[string]int `json:"pending_by_what_installing_takes"`
	}
	ask := func(key string) counts {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+"/api/v2/overview", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var c counts
		if err := json.Unmarshal(raw, &c); resp.StatusCode != 200 || err != nil || c.Reporting == nil || c.Waiting == nil {
			t.Fatalf("the overview: %d %v\n%s", resp.StatusCode, err, raw)
		}
		return c
	}
	sum := func(m map[string]int) (n int) {
		for _, v := range m {
			n += v
		}
		return n
	}
	// adds says whether the counts of one answer agree among themselves.
	adds := func(what string, c counts) {
		t.Helper()
		if c.Devices != *c.Reporting+c.NotReporting+*c.Waiting {
			t.Errorf("%s: %d devices, and %d reporting, %d not and %d waiting", what, c.Devices, *c.Reporting, c.NotReporting, *c.Waiting)
		}
		if c.UpToDate > *c.Reporting || c.Pending > *c.Reporting || c.Security > c.Pending || c.Restart > *c.Reporting {
			t.Errorf("%s: more devices in a count than report: %+v, of %d reporting", what, c, *c.Reporting)
		}
		if sum(c.ByKind) != c.Updates || sum(c.ByTakes) != c.Updates {
			t.Errorf("%s: %d updates pending, %d by kind (%v) and %d by what installing takes (%v)", what, c.Updates, sum(c.ByKind), c.ByKind, sum(c.ByTakes), c.ByTakes)
		}
	}

	// While both report, the site's key counts its three devices: two
	// that report, with three updates each, and one that waits.
	before, wide := ask(some), ask(every)
	adds("a key for one site, all reporting", before)
	adds("a key for every device, all reporting", wide)
	if before.Devices != 3 || *before.Reporting != 2 || *before.Waiting != 1 || before.NotReporting != 0 || before.Pending != 2 ||
		before.Security != 2 || before.Restart != 1 || before.Updates != 6 || before.ByKind["apt"] != 4 || before.ByKind["snap"] != 2 {
		t.Errorf("with both reporting: %+v", before)
	}

	// One stops. It is counted as that, and its three updates are in no
	// count, by kind or by what installing them takes.
	s.p.mu.Lock()
	s.p.devices[ids["web-02"]].LastSeen = time.Now().Add(-72 * time.Hour)
	s.p.mu.Unlock()
	after, wideAfter := ask(some), ask(every)
	adds("a key for one site, one stopped", after)
	adds("a key for every device, one stopped", wideAfter)
	if after.Devices != 3 || *after.Reporting != 1 || *after.Waiting != 1 || after.NotReporting != 1 || after.Pending != 1 ||
		after.Security != 1 || after.Restart != 0 || after.Updates != 3 || after.ByKind["apt"] != 2 || after.ByKind["snap"] != 1 {
		t.Errorf("with one stopped: %+v", after)
	}
	for class, n := range before.ByTakes {
		if after.ByTakes[class]*2 != n {
			t.Errorf("updates that take %q: %d with both reporting and %d with one stopped, want half", class, n, after.ByTakes[class])
		}
	}
	if wideAfter.NotReporting != wide.NotReporting+1 || *wideAfter.Reporting != *wide.Reporting-1 || wideAfter.Updates != wide.Updates-3 ||
		sum(wideAfter.ByTakes) != sum(wide.ByTakes)-3 {
		t.Errorf("a key for every device: %+v before and %+v after one stopped", wide, wideAfter)
	}
}
