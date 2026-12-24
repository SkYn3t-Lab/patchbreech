// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Every page's spreadsheet holds what that page's filters leave, and the
// page's link to it carries them. Two made-up devices report enough of
// everything for each filter to have something to keep and something to
// leave out.
func TestEverySheetHoldsWhatItsPagesFiltersLeave(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	report := func(name, more string) string {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"0.38.0","interval":3600,"providers":["apt"]` + more + `}`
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
	report("alpha-01", `,"updates":[
		{"provider":"apt","name":"zz-curl","current":"8.5.0-1","target":"8.5.0-2","security":true,"cves":["CVE-2026-91001"],"severity":"critical"},
		{"provider":"apt","name":"zz-bash","current":"5.2-1","target":"5.2-2"},
		{"provider":"apt","name":"linux-image-generic","current":"6.8.0-1","target":"6.8.0-2"}],
		"asset":{"maker":"Zzmaker","model":"Alpha","serial":"ZZA1","system":"Ubuntu 24.04"},
		"software":[{"kind":"apt","name":"zz-curl","version":"8.5.0-1"},{"kind":"apt","name":"zz-openssl","version":"3.0.13"},{"kind":"snap","name":"zz-snapped","version":"1"}],
		"compliance":{"catalog":"linux-1","results":[
			{"id":"zz-root-login","group":"ssh","title":"Zz root","why":"w","status":"failed","found":"yes","fix":"Set it to no."},
			{"id":"zz-firewall","group":"system","title":"Zz firewall","why":"w","status":"passed","found":"on"}]},
		"inside":{"containers":[{"name":"zz-proxy","id":"aa11","image":"nginx:1.27","image_id":"sha256:01","system":"Debian GNU/Linux 12","system_id":"debian","version":"12","state":"read","read_at":"2026-10-07T10:00:00Z",
			"packages":[{"kind":"apt","name":"zz-openssl","version":"3.0.11-1"}]}]}`)
	beta := report("beta-02", `,"updates":[
		{"provider":"apt","name":"zz-curl","current":"8.5.0-1","target":"8.5.0-2","security":true,"cves":["CVE-2026-91001"],"severity":"critical"}],
		"asset":{"maker":"Zzmaker","model":"Beta","serial":"ZZB2","system":"Ubuntu 24.04"},
		"software":[{"kind":"apt","name":"zz-curl","version":"8.5.0-1"},{"kind":"apt","name":"zz-zlib","version":"1.3"}],
		"compliance":{"catalog":"linux-1","results":[
			{"id":"zz-root-login","group":"ssh","title":"Zz root","why":"w","status":"passed","found":"no"}]},
		"inside":{"containers":[{"name":"zz-cache","id":"bb22","image":"example.com/cache:1","image_id":"sha256:02","state":"no-shell","note":"There is no shell in this container.","read_at":"2026-10-07T10:00:00Z"}]}`)
	v := s.account("vera", "viewer")

	// Each case: a sheet with a filter, how many lines it must hold, and
	// what every one of them must say, as a column's heading and a value.
	for _, c := range []struct {
		what, sheet string
		lines       int
		column, is  string
		page, link  string
	}{
		{"patches by name", "/patches.csv?q=zz-bash", 1, "name", "zz-bash", "/patches?q=zz-bash", `href="/patches.csv?q=zz-bash"`},
		{"patches by a name two devices need", "/patches.csv?q=zz-curl", 2, "name", "zz-curl", "", ""},
		{"patches by what installing takes", "/patches.csv?impact=restart&q=linux-image-generic", 1, "installing takes", "restart", "", ""},
		{"vulnerabilities on one device", "/vulnerabilities.csv?device=" + beta, 1, "device", "beta-02", "/vulnerabilities?device=" + beta, `href="/vulnerabilities.csv?device=` + beta + `"`},
		{"vulnerabilities by name", "/vulnerabilities.csv?q=cve-2026-91001", 2, "vulnerability", "CVE-2026-91001", "", ""},
		{"vulnerabilities by rating and name", "/vulnerabilities.csv?rated=critical&q=cve-2026-91001", 2, "rated", "critical", "", ""},
		{"the inventory by a serial number", "/inventory.csv?q=zzb2", 1, "device", "beta-02", "/inventory?q=zzb2", `href="/inventory.csv?q=zzb2"`},
		{"software by name", "/inventory/software.csv?q=zz-curl", 2, "name", "zz-curl", "/inventory/software?q=zz-curl", `href="/inventory/software.csv?q=zz-curl"`},
		{"software by kind and name", "/inventory/software.csv?kind=snap&q=zz-", 1, "name", "zz-snapped", "", ""},
		{"software on one device", "/inventory/software.csv?device=" + beta, 2, "device", "beta-02", "", ""},
		{"security settings by result and name", "/security-settings.csv?result=failed&q=zz-root", 1, "result", "failed", "/security-settings?result=failed", `href="/security-settings.csv?result=failed"`},
		{"security settings of one device", "/security-settings.csv?device=" + beta, 1, "device", "beta-02", "", ""},
		{"security settings by name", "/security-settings.csv?q=zz-root-login", 2, "check", "zz-root-login", "", ""},
		{"containers by name", "/containers.csv?q=zz-proxy", 1, "container", "zz-proxy", "/containers?q=zz-proxy", `href="/containers.csv?q=zz-proxy"`},
		{"containers that could not be read, on one device", "/containers.csv?show=unread&device=" + beta, 1, "container", "zz-cache", "", ""},
		{"devices by name", "/devices.csv?q=alpha-0", 1, "device", "alpha-01", "", ""},
	} {
		heading, lines := sheetOf(t, v, c.sheet)
		at := -1
		for i, name := range heading {
			if name == c.column {
				at = i
			}
		}
		if at < 0 {
			t.Errorf("%s: the sheet has no column %q: %v", c.what, c.column, heading)
			continue
		}
		if len(lines) != c.lines {
			t.Errorf("%s: %s has %d lines, want %d: %v", c.what, c.sheet, len(lines), c.lines, lines)
		}
		for _, line := range lines {
			if line[at] != c.is {
				t.Errorf("%s: a line the filter should not have left, %q in the column %q: %v", c.what, line[at], c.column, line)
			}
		}
		if _, all := sheetOf(t, v, strings.SplitN(c.sheet, "?", 2)[0]); len(all) <= len(lines) {
			t.Errorf("%s: the whole sheet has %d lines, no more than the filtered one", c.what, len(all))
		}
		if c.page != "" {
			if _, page := v.get(c.page); !strings.Contains(page, c.link) {
				t.Errorf("%s: the page %s does not lead to its own sheet with %s", c.what, c.page, c.link)
			}
		}
	}
	// A filter that is not one is no filter, as on the pages.
	if _, lines := sheetOf(t, v, "/patches.csv?impact=made-up&q=zz-bash"); len(lines) != 1 {
		t.Errorf("a made-up class of what installing takes left %d lines", len(lines))
	}
	if _, lines := sheetOf(t, v, "/security-settings.csv?result=made-up&q=zz-root-login"); len(lines) != 2 {
		t.Errorf("a made-up result left %d lines", len(lines))
	}
}
