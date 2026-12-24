// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// No page shows more devices than a page of a list holds, whatever the
// number of devices there are, and no form offers more devices to tick or
// to choose than a picker shows at a time.
//
// This is the rule every page is built to, held in one place: a fleet of
// six hundred devices, each with something for every page to say of it
// (an update that fixes a vulnerability, a package, security settings, a
// container whose reading says something, a tag), and every page and form
// of the portal read once. A new page that lists every device there is,
// or names them beside a count, fails here.
func TestNoPageShowsEveryDevice(t *testing.T) {
	if testing.Short() {
		t.Skip("six hundred devices")
	}
	defer logs.Reset()
	s := newSite(t)
	const fleet = 600
	if err := s.p.SaveTag("test", Tag{Name: "site:one"}); err != nil {
		t.Fatal(err)
	}
	var first string
	for n := 0; n < fleet; n++ {
		tok, _ := s.p.NewEnrollToken()
		name := fmt.Sprintf("unit-%04d", n)
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			first = id
		}
		r := &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"},
			Updates:  []model.Update{{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2033-0001"}}},
			Software: []model.Package{{Kind: "apt", Name: "openssl", Version: "1"}},
			Asset:    &model.Asset{Maker: "Example", Model: "Example Desktop 100", System: "Ubuntu 24.04 LTS", SystemID: "ubuntu", Version: "24.04"},
			Compliance: &model.Compliance{Catalog: "linux-1", Results: []model.ComplianceResult{
				{ID: "ssh-root-login", Group: "ssh", Title: "Root cannot sign in over SSH", Status: model.ComplianceFailed, Found: "PermitRootLogin yes"}}},
			Inside: &model.Inside{Containers: []model.InsideContainer{{Name: "web", ID: "c1", Image: "example.com/web:1", State: model.InsideNotRead, Note: "It is paused.", ReadAt: time.Now()}},
				Note: "The list was cut."},
		}
		if err := s.p.Accept(id, secret, r); err != nil {
			t.Fatal(err)
		}
		if err := s.p.SetDeviceTags("test", id, []string{"site:one"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.SaveRule("test", support.Rule{Kind: "apt", Pattern: "openssl", Must: support.Absent}); err != nil {
		t.Logf("no software rule was made for this test: %v", err)
	}
	admin := s.account("the-admin", "admin")
	if _, err := s.p.NewAPIKey("the-admin", "one device", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesChosen, IDs: []string{first}}); err != nil {
		t.Fatal(err)
	}

	device := regexp.MustCompile(`/devices/([0-9a-f]{12})\b`)
	choice := regexp.MustCompile(`<(?:option|input type="checkbox" name="(?:device|ids?)")[^>]* value="([0-9a-f]{12})"`)
	named := regexp.MustCompile(`unit-\d{4}`)
	for _, path := range []string{"/", "/?tag=site:one", "/?of=cve:CVE-2033-0001", "/?of=software:apt|openssl", "/?of=setting:failed|ssh-root-login", "/?of=container-notes",
		"/dashboard", "/dashboard?by=site&days=365", "/patches", "/vulnerabilities", "/security-settings", "/inventory", "/inventory/software", "/containers",
		"/containers?show=unread", "/support", "/rules", "/reports", "/jobs", "/jobs/new", "/policies", "/policies/new", "/scripts", "/tags", "/activity", "/logs",
		"/settings", "/accounts", "/roles", "/account", "/add"} {
		status, page := admin.get(strings.ReplaceAll(strings.ReplaceAll(path, "|", "%7C"), ":", "%3A"))
		if status != 200 {
			t.Errorf("%s answers %d", path, status)
			continue
		}
		shown := map[string]bool{}
		for _, m := range device.FindAllStringSubmatch(page, -1) {
			shown[m[1]] = true
		}
		if len(shown) > listMost {
			t.Errorf("%s shows %d devices of %d: more than the %d a page of a list holds", path, len(shown), fleet, listMost)
		}
		offered := map[string]bool{}
		for _, m := range choice.FindAllStringSubmatch(page, -1) {
			offered[m[1]] = true
		}
		// The Devices page has a box to tick beside each device it lists.
		if most := pickMost; len(offered) > most && !(strings.HasPrefix(path, "/?") || path == "/") {
			t.Errorf("%s offers %d devices to choose from at once: more than the %d a picker shows", path, len(offered), most)
		}
		// Names beside a count, or anywhere but in a list's own lines.
		if names := len(named.FindAllString(page, -1)); names > 3*listMost {
			t.Errorf("%s names devices %d times", path, names)
		}
		if len(page) > 3<<20 {
			t.Errorf("%s is %d bytes", path, len(page))
		}
	}
}
