// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Of vulnerabilities rated alike the likeliest to be attacked come first, on
// the page and in the API; asked for by likelihood, the likeliest of all do;
// and one attackers are known to use stays ahead of a mere score.
func TestTheLikeliestComeFirst(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "made-up")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.p.Accept(id, secret, &model.Report{Hostname: "made-up", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: []model.Update{
		{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2032-0001", "CVE-2032-0002", "CVE-2032-0003"}},
		{Provider: "apt", Name: "zz-tool", Current: "1", Target: "2", Security: true, Severity: "low", CVEs: []string{"CVE-2032-0004", "CVE-2032-0005"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SaveTag("test", Tag{Name: "site:one"}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags("test", id, []string{"site:one"}); err != nil {
		t.Fatal(err)
	}
	admin := s.account("ann", "admin")
	pages := []string{"/vulnerabilities?device=" + id, "/patches?q=zz-tool", "/devices/" + id}
	for _, path := range pages {
		if _, page := admin.get(path); strings.Contains(page, "EPSS") || strings.Contains(page, "Likelihood") {
			t.Errorf("%s speaks of scores there are none of", path)
		}
	}

	scores, err := updates.ReadLikelihoods(strings.NewReader("cve,epss,percentile\nCVE-2032-0001,0.00100,0.10000\nCVE-2032-0003,0.40000,0.98000\nCVE-2032-0004,0.70000,0.99000\nCVE-2032-0005,0.00200,0.20000\n"))
	if err != nil {
		t.Fatal(err)
	}
	s.p.learnLikelihoods(scores)
	order := func(page string) []string {
		var out []string
		for _, part := range strings.Split(page, "CVERecord?id=")[1:] {
			out = append(out, part[:len("CVE-2032-0001")])
		}
		return out
	}
	const one, two, three, four, five = "CVE-2032-0001", "CVE-2032-0002", "CVE-2032-0003", "CVE-2032-0004", "CVE-2032-0005"
	_, page := admin.get("/vulnerabilities?device=" + id)
	if got, want := order(page), []string{three, one, two, four, five}; !slices.Equal(got, want) {
		t.Errorf("the page's order is %v, want %v", got, want)
	}
	for _, words := range []string{">40%</span>", ">under 1%</span>", ">no score</span>", ">70%</span>"} {
		if !strings.Contains(page, words) {
			t.Errorf("the page does not say %s", words)
		}
	}
	_, page = admin.get("/vulnerabilities?by=likelihood&device=" + id)
	if got, want := order(page), []string{four, three, five, one, two}; !slices.Equal(got, want) {
		t.Errorf("by likelihood the order is %v, want %v", got, want)
	}
	if !strings.Contains(page, "&amp;by=likelihood") {
		t.Error("the page's filters forget the order")
	}
	if _, page := admin.get("/patches?q=zz-tool"); !strings.Contains(page, "EPSS 70%</span>") {
		t.Error("an update does not have the highest score among what it fixes")
	}
	if _, page := admin.get("/devices/" + id); !strings.Contains(page, "EPSS 70%</span>") || !strings.Contains(page, "EPSS 40%</span>") {
		t.Error("the device's page does not have the scores")
	}
	if _, sheet := admin.get("/vulnerabilities.csv?device=" + id); !strings.Contains(sheet, ",0.40000") || !strings.Contains(sheet, "(EPSS)") {
		t.Errorf("the spreadsheet: %s", sheet)
	}

	may := map[string]string{areaVulns: levelRead, areaDevices: levelRead}
	type answered struct {
		ID         string   `json:"id"`
		EPSS       *float64 `json:"epss"`
		Percentile *float64 `json:"epss_percentile"`
	}
	for _, scope := range []KeyScope{{Grants: may, Devices: devicesAll}, {Grants: may, Devices: devicesTagged, Tags: []string{"site:one"}}} {
		ask := s.asker(s.key("ann", scope))
		for _, more := range []string{"", "&devices=count"} {
			for by, want := range map[string][]string{"": {three, one, two, four, five}, "likelihood": {four, three, five, one, two}} {
				var all []answered
				if code, said := ask("GET", "/api/v2/vulnerabilities?by="+by+more, "", &all); code != 200 {
					t.Fatalf("%s: %d %s", by, code, said)
				}
				var got []string
				for _, a := range all {
					if strings.HasPrefix(a.ID, "CVE-2032-") {
						got = append(got, a.ID)
					}
					if a.ID == three && (a.EPSS == nil || *a.EPSS != 0.4 || a.Percentile == nil || *a.Percentile != 0.98) || a.ID == two && a.EPSS != nil {
						t.Errorf("the scores of %s: %v %v", a.ID, a.EPSS, a.Percentile)
					}
				}
				if !slices.Equal(got, want) {
					t.Errorf("the API, %s by %q%s: %v, want %v", scope.Devices, by, more, got, want)
				}
			}
		}
		if code, said := ask("GET", "/api/v2/vulnerabilities?by=luck", "", nil); code != 400 || !strings.Contains(said, "by is likelihood") {
			t.Errorf("an order nobody knows: %d %s", code, said)
		}
	}
	for _, path := range []string{"/api/v2/devices/" + id, "/api/v2/patches?name=zz-tool"} {
		if _, said := s.asker(s.key("ann", KeyScope{Grants: may, Devices: devicesAll}))("GET", path, "", nil); !strings.Contains(strings.ReplaceAll(said, " ", ""), `"epss":0.7`) {
			t.Errorf("%s has no score: %s", path, said)
		}
		if _, said := s.asker(s.key("ann", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll}))("GET", path, "", nil); strings.Contains(said, "epss") {
			t.Errorf("%s gives a score to a key that may not see vulnerabilities", path)
		}
	}

	// Known to be used beats every score, unless the order asked for is the
	// likelihood itself.
	s.p.learnExploited(map[string]bool{five: true})
	if lines := s.p.vulnLines(); lines[0].ID != five {
		t.Errorf("the one attackers use is not first: %+v", lines[0])
	}
}
