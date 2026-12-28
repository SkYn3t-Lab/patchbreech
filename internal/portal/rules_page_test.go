// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A rule's pattern as the database is asked for it.
func TestSoftwareLike(t *testing.T) {
	for pattern, want := range map[string]string{
		"telnet*":   "telnet%",
		"lib?ssl":   "lib_ssl",
		"OpenSSL":   "openssl",
		"100%_done": `100\%\_done`,
		`a\b`:       `a\\b`,
	} {
		if got := softwareLike(pattern); got != want {
			t.Errorf("%q is asked for as %q, and should be %q", pattern, got, want)
		}
	}
}

// Rules about software are made, checked against what every device
// reported, and deleted; the page lists what breaks each one, and who may
// make a rule is not who may read them.
func TestSoftwareRules(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	report := func(name string, software string) {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		if software == "-" {
			return
		}
		body := `{"hostname":"` + name + `","os":"linux","arch":"amd64","agent":"0.40.0","interval":3600,"providers":["apt"],"updates":[],"software":[` + software + `]}`
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
	}
	pkg := func(kind, name, version string) string {
		return fmt.Sprintf(`{"kind":%q,"name":%q,"version":%q}`, kind, name, version)
	}
	report("web-a", pkg("apt", "openssl", "3.0.13-0ubuntu3")+","+pkg("apt", "telnet", "0.17")+","+pkg("apt", "auditd", "1:3.1"))
	report("web-b", pkg("apt", "openssl", "3.0.2-0ubuntu1")+","+pkg("apt", "telnetd", "0.17")+","+pkg("apt", "auditd", "1:3.1"))
	report("db-c", pkg("apt", "openssl", "3.0.13-0ubuntu3.1")+","+pkg("apt", "curl", "8.5.0"))
	report("quiet-d", "-")
	if err := s.p.SaveTag("test", Tag{Name: "site:web"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web-a", "web-b"} {
		if err := s.p.SetDeviceTags("test", ids[name], []string{"site:web"}); err != nil {
			t.Fatal(err)
		}
	}
	// A new site comes with devices of its own, which reported software:
	// their access is ended, and a rule holds for no such device.
	for _, d := range s.p.Devices() {
		mine := false
		for _, id := range ids {
			mine = mine || id == d.ID
		}
		if !mine {
			if err := s.p.Revoke("test", d.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	admin := s.account("the-admin", "admin")
	make := func(f url.Values) (int, string) { return admin.post("/settings/rules", f) }
	for what, f := range map[string]url.Values{
		"no telnet":       {"name": {"No telnet anywhere"}, "pattern": {"telnet*"}, "must": {"absent"}},
		"openssl current": {"kind": {"apt"}, "pattern": {"openssl"}, "must": {"atleast"}, "version": {"3.0.13-0ubuntu3"}},
		"auditd on web":   {"name": {"Audit daemon on web"}, "kind": {"apt"}, "pattern": {"auditd"}, "must": {"present"}, "tag": {"site:web"}},
		"curl everywhere": {"name": {"curl everywhere"}, "pattern": {"curl"}, "must": {"present"}},
	} {
		if status, body := make(f); status != 303 {
			t.Fatalf("making the rule %s: %d %s", what, status, text.Clip(body, 300))
		}
	}
	by := map[string]ruleCheck{}
	for _, r := range s.p.rules() {
		by[support.RuleLabel(r)] = s.p.checkRule(r, ruleFleetOf(s.p.Devices()), true)
		// The counts are the same when nothing is listed.
		if listed, counted := by[support.RuleLabel(r)], s.p.checkRule(r, ruleFleetOf(s.p.Devices()), false); len(counted.Findings) != 0 ||
			[4]int{listed.Holds, listed.Unreported, listed.Broken, listed.Uncertain} != [4]int{counted.Holds, counted.Unreported, counted.Broken, counted.Uncertain} {
			t.Errorf("%q counts differently when it lists nothing: %+v", support.RuleLabel(r), counted)
		}
	}
	for label, want := range map[string][4]int{
		// holds for, break it, could not be checked, findings
		"No telnet anywhere":  {4, 2, 1, 3},
		"Audit daemon on web": {2, 0, 0, 0},
		"curl everywhere":     {4, 2, 1, 3},
		"apt packages named openssl must be at least version 3.0.13-0ubuntu3": {4, 1, 1, 2},
	} {
		c, ok := by[label]
		if !ok {
			t.Errorf("there is no rule called %q among %d", label, len(by))
			continue
		}
		if got := [4]int{c.Holds, c.Broken, c.Uncertain, len(c.Findings)}; got != want {
			t.Errorf("%q holds for, is broken by, could not be checked on, and found %v, and should %v: %+v", label, got, want, c.Findings)
		}
	}
	if f := by["apt packages named openssl must be at least version 3.0.13-0ubuntu3"].Findings; len(f) == 0 || f[0].Device != "web-b" || f[0].State != support.Broken || !strings.Contains(f[0].Text, "older than the 3.0.13-0ubuntu3") {
		t.Errorf("the device with an older openssl is not first among what the rule found: %+v", f)
	}
	if f := by["curl everywhere"].Findings; len(f) < 2 || f[0].Device != "web-a" || f[1].Device != "web-b" || !strings.Contains(f[0].Text, "must be. Install it.") {
		t.Errorf("the devices without curl: %+v", f)
	}

	// The page: every rule with its counts, one rule opened, the sheet.
	_, page := admin.get("/rules")
	if n := strings.Count(page, `<a href="/rules?rule=`); n != 4 || !strings.Contains(page, `<h1>Software rules</h1><span class="count">4</span>`) || !strings.Contains(page, ">Software rules</a>") {
		t.Errorf("the page lists %d rules of 4", n)
	}
	telnet := regexp.MustCompile(`<a href="/rules\?rule=([0-9a-f]+)">No telnet anywhere</a>`).FindStringSubmatch(page)
	if telnet == nil {
		t.Fatal("the page does not link to the rule about telnet")
	}
	_, open := admin.get("/rules?rule=" + telnet[1])
	for _, want := range []string{
		`<a href="/devices/` + ids["web-a"] + `">web-a</a>`, `<span class="label danger">breaks it</span>`, "telnetd", "says it must not be. Remove it.",
		`<a href="/devices/` + ids["quiet-d"] + `">quiet-d</a>`, `<span class="label warn">not checked</span>`, "has not reported what is installed on it",
	} {
		if !strings.Contains(open, want) {
			t.Errorf("the opened rule lacks %s", want)
		}
	}
	if strings.Index(open, ">web-b</a>") > strings.Index(open, ">quiet-d</a>") {
		t.Error("what breaks the rule is not listed before what could not be checked")
	}
	_, sheet := admin.get("/rules.csv?rule=" + telnet[1])
	if strings.Count(sheet, "\n") != 4 || !strings.Contains(sheet, "No telnet anywhere,packages named telnet* must not be installed,web-a,breaks the rule,apt,telnet,0.17,") {
		t.Errorf("the spreadsheet of one rule: %s", text.Clip(sheet, 500))
	}
	if _, all := admin.get("/rules.csv"); strings.Count(all, "\n") <= strings.Count(sheet, "\n") {
		t.Error("the spreadsheet of every rule holds no more than one rule's")
	}

	// What is refused, with the form given back as it was typed.
	status, body := make(url.Values{"name": {"half a rule"}, "pattern": {"openssl"}, "must": {"atleast"}})
	if status != 400 || !strings.Contains(body, "needs a kind of package") || !strings.Contains(body, `value="half a rule"`) || len(s.p.rules()) != 4 {
		t.Errorf("a rule about a version without a kind: %d, and the form kept what was typed: %v", status, strings.Contains(body, `value="half a rule"`))
	}
	for what, f := range map[string]url.Values{
		"a pattern of every package": {"pattern": {"*"}, "must": {"absent"}},
		"a tag that is not one":      {"pattern": {"nmap"}, "must": {"absent"}, "tag": {"no-such-tag"}},
		"the same rule again":        {"name": {"another name"}, "pattern": {"telnet*"}, "must": {"absent"}},
		"nothing asked":              {"pattern": {"nmap"}},
	} {
		if status, _ := make(f); status != 400 {
			t.Errorf("%s was answered %d and should be refused with 400", what, status)
		}
	}
	if len(s.p.rules()) != 4 {
		t.Errorf("a refused rule was kept: %d rules", len(s.p.rules()))
	}

	// Reading is for whoever reads the inventory; making and deleting for
	// whoever changes the settings.
	viewer := s.account("vera", "viewer")
	if status, page := viewer.get("/rules"); status != 200 || strings.Contains(page, `action="/settings/rules`) || !strings.Contains(page, "No telnet anywhere") {
		t.Errorf("a viewer reading the rules: %d, and is offered to make or delete one: %v", status, strings.Contains(page, `action="/settings/rules`))
	}
	if status, _ := viewer.post("/settings/rules", url.Values{"pattern": {"nmap"}, "must": {"absent"}}); status != 403 {
		t.Errorf("a viewer making a rule: %d", status)
	}
	if status, _ := s.account("omar", "operator").post("/settings/rules/"+telnet[1]+"/delete", nil); status != 403 || len(s.p.rules()) != 4 {
		t.Errorf("an operator deleting a rule: %d", status)
	}
	if status, _ := admin.post("/settings/rules/"+telnet[1]+"/delete", nil); status != 303 || len(s.p.rules()) != 3 {
		t.Errorf("an admin deleting a rule: %d, %d left", status, len(s.p.rules()))
	}
	if status, _ := admin.post("/settings/rules/nosuchrule/delete", nil); status != 404 {
		t.Errorf("deleting a rule that is not there: %d", status)
	}
	if _, record := admin.get("/activity?q=software+rule"); !strings.Contains(record, "Made the software rule") || !strings.Contains(record, "Deleted the software rule") {
		t.Error("making and deleting a rule are not in the activity record")
	}
}
