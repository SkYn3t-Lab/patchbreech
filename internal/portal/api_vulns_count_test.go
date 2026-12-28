// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The API's list of vulnerabilities can be asked for a chosen number at a
// time, and without the devices under each: ?devices=count answers how
// many wait in place of the devices themselves. What is not asked for is
// answered as it always was, and a key for some devices is told of its own
// devices only in either form.
func TestTheAPIsVulnerabilitiesWithoutTheirDevices(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for n, name := range []string{"web-01", "web-02", "db-01"} {
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		updates := []model.Update{
			{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2033-0001"}},
			{Provider: "apt", Name: "libssl3", Current: "1", Target: "2", Security: true, Severity: "important", CVEs: []string{"CVE-2033-0001"}},
		}
		if n < 2 {
			updates = append(updates, model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true, Severity: "low", CVEs: []string{"CVE-2033-0002"}})
		}
		if n == 0 {
			updates = append(updates, model.Update{Provider: "apt", Name: "zlib1g", Current: "1", Target: "2", Security: true, Severity: "moderate", CVEs: []string{"CVE-2033-0003"}})
		}
		if err := s.p.Accept(id, secret, &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: updates}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.SaveTag("test", Tag{Name: "site:one"}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags("test", ids["web-02"], []string{"site:one"}); err != nil {
		t.Fatal(err)
	}
	s.account("alex", "admin")
	grants := map[string]string{areaVulns: levelRead, areaDevices: levelRead, areaInventory: levelRead}
	every, err := s.p.NewAPIKey("alex", "every device", "", KeyScope{Grants: grants, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	some, err := s.p.NewAPIKey("alex", "one site", "", KeyScope{Grants: grants, Devices: devicesTagged, Tags: []string{"site:one"}})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(key, path string) (int, http.Header, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", s.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header, string(raw)
	}
	// One vulnerability as either form answers it, with which of the two
	// fields about its devices the answer had.
	type item struct {
		ID      string   `json:"id"`
		Rated   string   `json:"rated"`
		FixedBy []string `json:"fixed_by"`
		Devices *[]struct {
			ID      string   `json:"id"`
			Name    string   `json:"name"`
			Updates []string `json:"updates"`
		} `json:"devices"`
		Total *int `json:"devices_total"`
	}
	list := func(key, path string) ([]item, http.Header) {
		t.Helper()
		status, h, raw := ask(key, path)
		if status != 200 {
			t.Fatalf("%s: %d %s", path, status, raw)
		}
		var out []item
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("%s did not answer a list: %v\n%s", path, err, raw)
		}
		return out, h
	}

	// What is not asked for is answered as before: every device under each
	// vulnerability, no count, and devices=list is that same answer.
	_, _, plain := ask(every, "/api/v2/vulnerabilities")
	if _, _, named := ask(every, "/api/v2/vulnerabilities?devices=list"); named != plain {
		t.Errorf("devices=list is not the answer nothing asks for:\n%s\nand\n%s", named, plain)
	}
	if strings.Contains(plain, "devices_total") {
		t.Errorf("the answer nothing asks for has a count: %s", plain)
	}

	for _, c := range []struct {
		what, key string
		waiting   map[string]int
	}{
		{"a key for every device", every, map[string]int{"CVE-2033-0001": 3, "CVE-2033-0002": 2, "CVE-2033-0003": 1}},
		{"a key for one site", some, map[string]int{"CVE-2033-0001": 1, "CVE-2033-0002": 1}},
	} {
		full, fullHead := list(c.key, "/api/v2/vulnerabilities")
		counts, countHead := list(c.key, "/api/v2/vulnerabilities?devices=count")
		if len(full) != len(counts) || fullHead.Get("X-Total-Count") != countHead.Get("X-Total-Count") {
			t.Fatalf("%s: %d vulnerabilities with their devices and %d without, of %s and %s", c.what,
				len(full), len(counts), fullHead.Get("X-Total-Count"), countHead.Get("X-Total-Count"))
		}
		seen := map[string]int{}
		for i, f := range full {
			n := counts[i]
			if n.ID != f.ID || n.Rated != f.Rated || strings.Join(n.FixedBy, ",") != strings.Join(f.FixedBy, ",") {
				t.Errorf("%s: line %d is %s %s by %v without its devices, and %s %s by %v with them", c.what, i, n.ID, n.Rated, n.FixedBy, f.ID, f.Rated, f.FixedBy)
				continue
			}
			if f.Devices == nil || f.Total != nil {
				t.Errorf("%s: %s with its devices has no devices, or has a count", c.what, f.ID)
				continue
			}
			if n.Devices != nil || n.Total == nil {
				t.Errorf("%s: %s without its devices has devices, or has no count", c.what, n.ID)
				continue
			}
			if *n.Total != len(*f.Devices) {
				t.Errorf("%s: %s counts %d devices and lists %d", c.what, n.ID, *n.Total, len(*f.Devices))
			}
			if c.key == some {
				for _, d := range *f.Devices {
					if d.Name != "web-02" {
						t.Errorf("a key for one site is told of %s under %s", d.Name, f.ID)
					}
				}
			}
			if strings.HasPrefix(n.ID, "CVE-2033-") {
				seen[n.ID] = *n.Total
			}
		}
		if len(seen) != len(c.waiting) {
			t.Errorf("%s is told of %v, want %v", c.what, seen, c.waiting)
		}
		for id, want := range c.waiting {
			if seen[id] != want {
				t.Errorf("%s: %s counts %d devices, want %d", c.what, id, seen[id], want)
			}
		}
	}

	// A chosen size is honored in either form, and the next page is named
	// with the form that was asked for.
	for _, key := range []string{every, some} {
		for _, form := range []string{"", "&devices=count"} {
			page, h := list(key, "/api/v2/vulnerabilities?limit=1"+form)
			if len(page) != 1 {
				t.Errorf("limit=1%s answered %d vulnerabilities", form, len(page))
			}
			if link := h.Get("Link"); !strings.Contains(link, "after=1") || !strings.Contains(link, "limit=1") || strings.Contains(link, "devices=count") != (form != "") {
				t.Errorf("limit=1%s names the next page as %q", form, link)
			}
		}
	}
	if page, h := list(every, "/api/v2/vulnerabilities?limit=5000&devices=count&rated=low"); len(page) != 1 || page[0].ID != "CVE-2033-0002" || h.Get("X-Total-Count") != "1" {
		t.Errorf("the low ones, counted: %+v of %s", page, h.Get("X-Total-Count"))
	}

	// The list of pending updates takes the same form: the count of each
	// update is the length of the list it replaces, for either key, and
	// what is not asked for is answered as before.
	type update struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Available string `json:"available"`
		Devices   *[]struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"devices"`
		Total *int `json:"devices_total"`
	}
	updates := func(key, path string) ([]update, http.Header, string) {
		t.Helper()
		status, h, raw := ask(key, path)
		if status != 200 {
			t.Fatalf("%s: %d %s", path, status, raw)
		}
		var out []update
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("%s did not answer a list: %v\n%s", path, err, raw)
		}
		return out, h, raw
	}
	_, _, plain = updates(every, "/api/v2/patches")
	if _, _, named := updates(every, "/api/v2/patches?devices=list"); named != plain {
		t.Errorf("devices=list is not the answer nothing asks for:\n%s\nand\n%s", named, plain)
	}
	if strings.Contains(plain, "devices_total") {
		t.Errorf("the answer nothing asks for has a count: %s", plain)
	}
	for _, c := range []struct {
		what, key string
		needed    map[string]int
	}{
		{"a key for every device", every, map[string]int{"openssl": 3, "libssl3": 3, "curl": 2, "zlib1g": 1}},
		{"a key for one site", some, map[string]int{"openssl": 1, "libssl3": 1, "curl": 1}},
	} {
		full, fullHead, _ := updates(c.key, "/api/v2/patches")
		counts, countHead, raw := updates(c.key, "/api/v2/patches?devices=count")
		if len(full) != len(counts) || fullHead.Get("X-Total-Count") != countHead.Get("X-Total-Count") {
			t.Fatalf("%s: %d updates with their devices and %d without, of %s and %s", c.what,
				len(full), len(counts), fullHead.Get("X-Total-Count"), countHead.Get("X-Total-Count"))
		}
		if strings.Contains(raw, `"devices":`) {
			t.Errorf("%s: the updates without their devices have devices: %s", c.what, raw)
		}
		seen := map[string]int{}
		for i, f := range full {
			n := counts[i]
			if n.Kind != f.Kind || n.Name != f.Name || n.Available != f.Available {
				t.Errorf("%s: line %d is %s %s without its devices, and %s %s with them", c.what, i, n.Name, n.Available, f.Name, f.Available)
				continue
			}
			if f.Devices == nil || f.Total != nil || n.Total == nil {
				t.Errorf("%s: %s has no devices or a count where they are asked for, or no count where it is", c.what, f.Name)
				continue
			}
			if *n.Total != len(*f.Devices) {
				t.Errorf("%s: %s counts %d devices and lists %d", c.what, n.Name, *n.Total, len(*f.Devices))
			}
			if c.key == some {
				for _, d := range *f.Devices {
					if d.Name != "web-02" {
						t.Errorf("a key for one site is told of %s under %s", d.Name, f.Name)
					}
				}
			}
			if _, ours := c.needed[n.Name]; ours || c.key == some {
				seen[n.Name] = *n.Total
			}
		}
		if len(seen) != len(c.needed) {
			t.Errorf("%s is told of %v, want %v", c.what, seen, c.needed)
		}
		for name, want := range c.needed {
			if seen[name] != want {
				t.Errorf("%s: %s counts %d devices, want %d", c.what, name, seen[name], want)
			}
		}
		for _, form := range []string{"", "&devices=count"} {
			page, h, _ := updates(c.key, "/api/v2/patches?limit=1"+form)
			if len(page) != 1 {
				t.Errorf("limit=1%s answered %d updates", form, len(page))
			}
			if link := h.Get("Link"); !strings.Contains(link, "after=1") || !strings.Contains(link, "limit=1") || strings.Contains(link, "devices=count") != (form != "") {
				t.Errorf("limit=1%s names the next page of updates as %q", form, link)
			}
		}
	}
	if page, h, _ := updates(every, "/api/v2/patches?devices=count&name=zlib"); len(page) != 1 || page[0].Total == nil || *page[0].Total != 1 || h.Get("X-Total-Count") != "1" {
		t.Errorf("one update by name, counted: %+v of %s", page, h.Get("X-Total-Count"))
	}

	// What is no number, or is outside the limits, is refused, on this
	// list and on the other long ones alike, and so is a form there is not.
	refused := map[string]string{"/api/v2/vulnerabilities?devices=none": "devices is list or count", "/api/v2/vulnerabilities?devices=count&limit=0": "limit is a number from 1 to 5000",
		"/api/v2/patches?devices=none": "devices is list or count", "/api/v2/patches?devices=count&limit=0": "limit is a number from 1 to 5000"}
	for _, path := range []string{"/api/v2/vulnerabilities", "/api/v2/patches", "/api/v2/devices", "/api/v2/software?name=ssl", "/api/v2/devices/" + ids["web-02"] + "/software"} {
		join := "?"
		if strings.Contains(path, "?") {
			join = "&"
		}
		for _, bad := range []string{"0", "-1", "5001", "many", "1.5"} {
			refused[path+join+"limit="+bad] = "limit is a number from 1 to 5000"
		}
		for _, key := range []string{every, some} {
			for _, fine := range []string{"1", "5000"} {
				if status, _, raw := ask(key, path+join+"limit="+fine); status != 200 {
					t.Errorf("%slimit=%s: %d %s", path+join, fine, status, raw)
				}
			}
		}
	}
	for path, why := range refused {
		for _, key := range []string{every, some} {
			status, _, raw := ask(key, path)
			var said struct {
				Error string `json:"error"`
			}
			if json.Unmarshal([]byte(raw), &said); status != http.StatusBadRequest || said.Error != why {
				t.Errorf("%s: %d %s, want 400 and %q", path, status, raw, why)
			}
		}
	}
}
