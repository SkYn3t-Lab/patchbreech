// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The API's list of vulnerabilities is answered a page at a time, each
// vulnerability with the devices that wait and the updates that fix it on
// each, the same for a key that sees every device, which the store is
// asked, and for a key for some devices, which is answered from those
// devices' own lists.
func TestTheAPIsVulnerabilitiesByPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for n, name := range []string{"Zeta", "alpha", "mid"} {
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		updates := []model.Update{
			{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2032-0001"}},
			{Provider: "apt", Name: "libssl3", Current: "1", Target: "2", Security: true, Severity: "important", CVEs: []string{"CVE-2032-0001"}},
		}
		if n == 0 {
			updates = append(updates, model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true, Severity: "low", CVEs: []string{"CVE-2032-0002"}},
				model.Update{Provider: "apt", Name: "none", Current: "1", Target: "", Security: true, Severity: "critical", CVEs: []string{"CVE-2032-0003"}})
		}
		if err := s.p.Accept(id, secret, &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: updates}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.SaveTag("test", Tag{Name: "site:one"}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags("test", ids["alpha"], []string{"site:one"}); err != nil {
		t.Fatal(err)
	}
	s.account("alex", "admin")
	grants := map[string]string{areaVulns: levelRead}
	every, err := s.p.NewAPIKey("alex", "every device", "", KeyScope{Grants: grants, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	some, err := s.p.NewAPIKey("alex", "one site", "", KeyScope{Grants: grants, Devices: devicesTagged, Tags: []string{"site:one"}})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(key, path string) (string, string, int) {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			return string(raw), "", resp.StatusCode
		}
		var list []struct {
			ID      string   `json:"id"`
			Rated   string   `json:"rated"`
			FixedBy []string `json:"fixed_by"`
			Devices []struct {
				ID      string   `json:"id"`
				Name    string   `json:"name"`
				Updates []string `json:"updates"`
			} `json:"devices"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, raw)
		}
		var out []string
		for _, v := range list {
			if !strings.HasPrefix(v.ID, "CVE-2032-") {
				continue // what the devices a site starts with wait for
			}
			line := fmt.Sprintf("%s %s by %s on", v.ID, v.Rated, strings.Join(v.FixedBy, ","))
			for _, d := range v.Devices {
				if d.ID != ids[d.Name] {
					t.Errorf("%s: the device %s is given the ID %s", path, d.Name, d.ID)
				}
				line += " " + d.Name + "(" + strings.Join(d.Updates, ",") + ")"
			}
			out = append(out, line)
		}
		return strings.Join(out, "; "), resp.Header.Get("X-Total-Count"), 200
	}
	wide := "CVE-2032-0001 critical by libssl3,openssl on alpha(openssl,libssl3) mid(openssl,libssl3) Zeta(openssl,libssl3)"
	narrow := "CVE-2032-0002 low by curl on Zeta(curl)"
	for _, c := range []struct{ what, key, path, want, total string }{
		{"everything", every, "/api/v2/vulnerabilities", wide + "; " + narrow, "3"},
		{"the first page of one", every, "/api/v2/vulnerabilities?limit=1", wide, "3"},
		{"the second page of one", every, "/api/v2/vulnerabilities?limit=1&after=1", narrow, "3"},
		{"beyond the end", every, "/api/v2/vulnerabilities?limit=1&after=9", "", "3"},
		{"by rating", every, "/api/v2/vulnerabilities?rated=low", narrow, "1"},
		{"by a rating nothing has", every, "/api/v2/vulnerabilities?rated=moderate", "", "0"},
		{"a key for one site", some, "/api/v2/vulnerabilities", "CVE-2032-0001 critical by libssl3,openssl on alpha(openssl,libssl3)", "1"},
	} {
		if got, total, status := ask(c.key, c.path); got != c.want || total != c.total {
			t.Errorf("%s (%d):\n  %s, a total of %s\nwant\n  %s, a total of %s", c.what, status, got, total, c.want, c.total)
		}
	}
	if said, _, status := ask(every, "/api/v2/vulnerabilities?after=x"); status != 400 {
		t.Errorf("an after that is no number: %d %s", status, said)
	}
}
