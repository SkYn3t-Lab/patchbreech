// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// settled is a device whose last report holds these results, each written
// as "id status".
func settled(name string, results ...string) Device {
	c := &model.Compliance{Catalog: "linux-1"}
	for _, r := range results {
		id, status, _ := strings.Cut(r, " ")
		c.Results = append(c.Results, model.ComplianceResult{ID: id, Group: "ssh", Title: "Title of " + id, Why: "Why " + id, Status: status,
			Found: "found on " + name, Fix: "fix " + id, Refs: []string{"NIST SP 800-53 Rev. 5 AC-17"}})
	}
	return Device{ID: "id-" + name, Name: name, Report: &model.Report{Compliance: c}}
}

func namesOf(list []settingOn) string {
	var out []string
	for _, on := range list {
		out = append(out, on.Name)
	}
	return strings.Join(out, " ")
}

func TestSecuritySettingsAcrossDevices(t *testing.T) {
	gone := settled("gone-01", "ssh-root-login failed", "ssh-kex failed")
	gone.Revoked = true
	devices := []Device{
		settled("web-01", "ssh-root-login failed", "ssh-kex passed", "fw-on not_checked", "mount-tmp not_applicable"),
		settled("db-01", "ssh-root-login failed", "ssh-kex failed", "fw-on failed", "mount-tmp passed"),
		settled("Edge-01", "ssh-root-login passed", "ssh-kex passed", "fw-on not_checked", "mount-tmp passed"),
		// A status nobody knows is a check that could not be made; a check
		// held twice counts once, as it first stood; one with no ID is no check.
		settled("odd-01", "ssh-root-login fine", "ssh-kex passed", "ssh-kex failed", " failed"),
		gone,
		{ID: "id-new-01", Name: "new-01"},
		{ID: "id-old-01", Name: "old-01", Report: &model.Report{}},
		{ID: "id-bare-01", Name: "bare-01", Report: &model.Report{Compliance: &model.Compliance{Catalog: "linux-1"}}},
	}
	checks, devs, totals := settingsOf(devices)

	if got, want := fmt.Sprint(totals.Devices, totals.Checks, totals.Failed, totals.NotChecked, totals.Passed, totals.NotApplied, totals.Checked()), "4 4 4 3 6 1 14"; got != want {
		t.Errorf("the totals are %s, want %s", got, want)
	}
	if got, want := namesOf(totals.Silent), "bare-01 new-01 old-01"; got != want {
		t.Errorf("the devices that report none are %q, want %q", got, want)
	}

	// The check failed on the most devices comes first; with as many
	// failures, the one more devices could not check; then by name.
	var order []string
	for _, c := range checks {
		order = append(order, fmt.Sprintf("%s %d/%d/%d/%d", c.ID, len(c.Failed()), len(c.NotChecked()), len(c.Passed()), len(c.NotApplied())))
	}
	if want := []string{"ssh-root-login 2/1/1/0", "fw-on 1/2/0/0", "ssh-kex 1/0/3/0", "mount-tmp 0/0/2/1"}; !reflect.DeepEqual(order, want) {
		t.Errorf("the checks are %v\nwant           %v", order, want)
	}
	if got, want := namesOf(checks[0].Failed()), "db-01 web-01"; got != want {
		t.Errorf("the first check failed on %q, want %q: a device whose access was ended is left out", got, want)
	}
	if got, want := namesOf(checks[0].NotChecked()), "odd-01"; got != want {
		t.Errorf("a status nobody knows counts as could not be checked on %q, want %q", got, want)
	}
	if got, want := namesOf(checks[2].Passed()), "Edge-01 odd-01 web-01"; got != want {
		t.Errorf("devices are named in order of their names whatever their case: %q, want %q", got, want)
	}
	if c := checks[0]; c.Title != "Title of ssh-root-login" || c.Group != "ssh" || c.Why != "Why ssh-root-login" {
		t.Errorf("a check keeps what the reports say of it: %+v", c)
	}

	// The device with the most failures comes first.
	var devOrder []string
	for _, d := range devs {
		devOrder = append(devOrder, fmt.Sprintf("%s %d/%d/%d/%d of %d", d.Name, d.Failed, d.NotChecked, d.Passed, d.NotApplied, d.Checked()))
	}
	if want := []string{"db-01 3/0/1/0 of 4", "web-01 1/1/1/1 of 4", "Edge-01 0/1/3/0 of 4", "odd-01 0/1/1/0 of 2"}; !reflect.DeepEqual(devOrder, want) {
		t.Errorf("the devices are %v\nwant            %v", devOrder, want)
	}

	// Nothing at all is nothing, not a fault.
	if checks, devs, totals := settingsOf(nil); len(checks)+len(devs)+totals.Checked()+len(totals.Silent) != 0 {
		t.Error("no devices gave something")
	}
}

func TestSecuritySettingsFilters(t *testing.T) {
	checks, devs, _ := settingsOf([]Device{
		settled("web-01", "ssh-root-login failed", "ssh-kex passed", "fw-on not_checked", "mount-tmp not_applicable"),
		settled("db-01", "ssh-root-login failed", "ssh-kex failed", "fw-on failed", "mount-tmp passed"),
		settled("edge-01", "ssh-root-login passed", "ssh-kex passed", "fw-on not_checked", "mount-tmp passed"),
	})
	ids := func(list []settingCheck) string {
		var out []string
		for _, c := range list {
			out = append(out, c.ID)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct{ what, result, q, want string }{
		{"everything", "", "", "ssh-root-login fw-on ssh-kex mount-tmp"},
		{"what failed somewhere", model.ComplianceFailed, "", "ssh-root-login fw-on ssh-kex"},
		{"what could not be checked somewhere, the most devices first", model.ComplianceNotChecked, "", "fw-on"},
		{"what passed somewhere, the most devices first", model.CompliancePassed, "", "ssh-kex mount-tmp ssh-root-login"},
		{"what does not apply somewhere", model.ComplianceNotApplied, "", "mount-tmp"},
		{"by part of an ID", "", "ssh-", "ssh-root-login ssh-kex"},
		{"by part of a title", "", "title of fw", "fw-on"},
		{"by group", "", "ssh", "ssh-root-login fw-on ssh-kex mount-tmp"},
		{"a result and words together", model.ComplianceFailed, "kex", "ssh-kex"},
		{"nothing", "", "zzzz", ""},
	} {
		if got := ids(filterChecks(checks, c.result, c.q)); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
	if got := ids(checks); got != "ssh-root-login fw-on ssh-kex mount-tmp" {
		t.Errorf("filtering changed the order of what it was given: %s", got)
	}

	var web settingDevice
	for _, d := range devs {
		if d.Name == "web-01" {
			web = d
		}
	}
	found := func(result, q string) string {
		var out []string
		for _, r := range filterResults(web.Results, result, q) {
			out = append(out, r.ID+"="+r.Status)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct{ what, result, q, want string }{
		{"one device, what failed first, then what is not known", "", "", "ssh-root-login=failed fw-on=not_checked ssh-kex=passed mount-tmp=not_applicable"},
		{"one result", model.CompliancePassed, "", "ssh-kex=passed"},
		{"words in what was found", "", "found on web", "ssh-root-login=failed fw-on=not_checked ssh-kex=passed mount-tmp=not_applicable"},
		{"words in the fix", "", "fix fw-on", "fw-on=not_checked"},
		{"a result nothing has", model.ComplianceFailed, "kex", ""},
	} {
		if got := found(c.result, c.q); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
}

func TestSecuritySettingsSpreadsheet(t *testing.T) {
	hostile := settled("=cmd()", "ssh-root-login failed")
	hostile.Report.Compliance.Results[0].Found = "+1 is what it said"
	gone := settled("gone-01", "ssh-root-login failed")
	gone.Revoked = true
	rows := settingsReport([]Device{settled("web-01", "ssh-kex passed", "fw-on not_checked"), hostile, gone, {ID: "x", Name: "new-01"}})
	if len(rows) != 4 {
		t.Fatalf("%d lines, want a heading and three results: %v", len(rows), rows)
	}
	if len(rows[0]) != 11 || rows[0][0] != "device" || rows[0][5] != "result" {
		t.Errorf("the heading is %v", rows[0])
	}
	want := [][]string{
		{"'=cmd()", "linux-1", "ssh-root-login", "ssh", "Title of ssh-root-login", "failed", "'+1 is what it said", "", "fix ssh-root-login", "Why ssh-root-login", "NIST SP 800-53 Rev. 5 AC-17"},
		{"web-01", "linux-1", "ssh-kex", "ssh", "Title of ssh-kex", "passed", "found on web-01", "", "fix ssh-kex", "Why ssh-kex", "NIST SP 800-53 Rev. 5 AC-17"},
		{"web-01", "linux-1", "fw-on", "ssh", "Title of fw-on", "could not be checked", "found on web-01", "", "fix fw-on", "Why fw-on", "NIST SP 800-53 Rev. 5 AC-17"},
	}
	if !reflect.DeepEqual(rows[1:], want) {
		t.Errorf("the lines are\n%v\nwant\n%v", rows[1:], want)
	}
}

// Nothing a person reads may call these checks by the name of a published
// benchmark, or claim anything about one beyond that they are not it.
func TestSecuritySettingsPageNamesNoBenchmark(t *testing.T) {
	page, err := webFS.ReadFile("web/secsettings.html")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(string(page) + strings.Join(settingsReport(nil)[0], " "))
	for _, word := range []string{"cis ", "cis-", "stig", "benchmark compliance", "compliant", "certif"} {
		if strings.Contains(text, word) {
			t.Errorf("the page or its spreadsheet says %q", word)
		}
	}
	if strings.Count(text, "compliance") != strings.Count(text, "--no-compliance") {
		t.Error("the page says compliance other than as the name of the agent's own flag")
	}
}

func TestTheSecuritySettingsPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	report := func(name string, c *model.Compliance) string {
		t.Helper()
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"hostname": name, "os": "linux", "arch": "amd64", "agent": "0.36.0", "interval": 3600, "providers": []string{"apt"}, "compliance": c})
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		resp.Body.Close()
		return id
	}
	app := report("app-01", settled("app-01", "ssh-root-login failed", "ssh-kex passed", "fw-on not_checked").Report.Compliance)
	report("<b>bold</b>", &model.Compliance{Catalog: "linux-1", Results: []model.ComplianceResult{{ID: "ssh-root-login", Title: "Title of ssh-root-login", Status: model.ComplianceFailed, Found: `<script>alert(1)</script>`}}})
	if err := s.p.SaveRole(builtIn, true, "patcher", "", map[string]string{areaDevices: levelRead, areaVulns: levelRead}); err != nil {
		t.Fatal(err)
	}
	viewer, patcher := s.account("vera", "viewer"), s.account("pat", "patcher")
	// What a check's count leads to: the devices in that state, and no others.
	for of, want := range map[string]int{"setting:failed|ssh-root-login": 2, "setting:passed|ssh-kex": 1, "setting:not_checked|fw-on": 1,
		"setting:not_applicable|fw-on": 0, "setting:failed|no-such-check": 0} {
		set, _, ok := s.p.devicesOf(of)
		if !ok || len(set) != want || want == 1 && !set[app] {
			t.Errorf("the devices of %s: %v, known %v; want %d", of, set, ok, want)
		}
	}
	if _, words, _ := s.p.devicesOf("setting:failed|ssh-root-login"); words != "failing ssh-root-login" {
		t.Errorf("the devices a check failed on are said as %q", words)
	}

	status, page := viewer.get("/security-settings")
	if status != 200 {
		t.Fatalf("the page, as a viewer: %d", status)
	}
	for _, want := range []string{
		"3 different checks on 2 devices, 4 results in all. 2 failed, 1 could not be checked, 1 passed and 0 do not apply.",
		`<tr data-check="ssh-root-login">`, `<a href="/?of=setting:failed|ssh-root-login">2 devices</a>`,
		`<a href="/?of=no-settings">2 devices report no security settings</a>.`, `&lt;b&gt;bold&lt;/b&gt;`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page across devices lacks %q", want)
		}
	}
	if strings.Contains(page, "<b>bold</b>") {
		t.Error("a device's name reached the page as markup")
	}
	if first := strings.Index(page, `data-check="ssh-root-login"`); first < 0 || first > strings.Index(page, `data-check="ssh-kex"`) {
		t.Error("the check failed on the most devices is not first")
	}

	status, page = viewer.get("/security-settings?device=" + app)
	for _, want := range []string{"of 3 checks, 1 failed, 1 could not be checked, 1 passed and 0 do not apply.", `data-check="ssh-root-login" data-result="failed"`,
		"found on app-01", "fix ssh-root-login", "Why ssh-root-login", "NIST SP 800-53 Rev. 5 AC-17", `<option value="` + app + `" selected>app-01</option>`} {
		if status != 200 || !strings.Contains(page, want) {
			t.Errorf("one device's page (%d) lacks %q", status, want)
		}
	}
	if _, page = viewer.get("/security-settings?device=" + app + "&result=passed"); strings.Count(page, "<tr data-check=") != 1 || !strings.Contains(page, `data-check="ssh-kex"`) {
		t.Error("one device's page, by result, does not show the one check that passed")
	}
	if _, page = viewer.get("/security-settings?result=nonsense&q=kex"); strings.Count(page, "<tr data-check=") != 1 {
		t.Error("a result that is none is not taken as no choice")
	}
	if _, page = viewer.get("/security-settings?device=" + s.device); !strings.Contains(page, ">web-01</a> reports no security settings.") {
		t.Error("a device with no results is not said to have none")
	}
	if status, page = viewer.get("/security-settings?device=../../x"); status != 200 || !strings.Contains(page, "No such device reports security settings.") {
		t.Errorf("a device that is not one: %d", status)
	}
	if _, page = viewer.get("/security-settings?device=" + app + "&q=%3Cscript%3E"); strings.Contains(page, "<script>") {
		t.Error("what was searched for reached the page as markup")
	}

	if status, sheet := viewer.get("/security-settings.csv"); status != 200 || strings.Count(sheet, "\n") != 5 || !strings.Contains(sheet, "app-01,linux-1,ssh-root-login,ssh,Title of ssh-root-login,failed,found on app-01,") {
		t.Errorf("the spreadsheet (%d):\n%s", status, sheet)
	}

	// The device's own page links to it, and the menu has it, for a reader
	// of the inventory and for nobody else.
	for who, v := range map[string]*visitor{"viewer": viewer, "patcher": patcher} {
		_, device := v.get("/devices/" + app)
		_, plain := v.get("/devices/" + s.device)
		_, menu := v.get("/account")
		got := []bool{strings.Contains(device, `href="/security-settings?device=`+app+`&amp;result=failed">1 failed</a>`), strings.Contains(device, `All 3 checks, with what each found`),
			strings.Contains(plain, `id="security-settings"`), strings.Contains(menu, `<a href="/security-settings"`)}
		want := []bool{who == "viewer", who == "viewer", false, who == "viewer"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("as %s, the device page's count, its link, the same on a device with no results, and the menu: %v, want %v", who, got, want)
		}
	}
	for _, path := range []string{"/security-settings", "/security-settings.csv", "/security-settings?device=" + app} {
		if status, page := patcher.get(path); status != http.StatusForbidden || strings.Contains(page, "ssh-root-login") {
			t.Errorf("%s, for a role without the inventory: %d", path, status)
		}
	}

	// A device whose access is ended leaves the page.
	if err := s.p.Revoke(builtIn, app); err != nil {
		t.Fatal(err)
	}
	if _, page = viewer.get("/security-settings"); strings.Contains(page, "app-01") || !strings.Contains(page, "1 different check on 1 device, 1 result in all.") {
		t.Error("a device whose access was ended is still on the page")
	}
}
