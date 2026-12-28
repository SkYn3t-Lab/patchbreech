// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// When a report is made next, for each kind of schedule.
func TestWhenAReportIsMadeNext(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// 2026-10-08 is a Thursday.
	for _, c := range []struct {
		r          Scheduled
		from, want string
	}{
		{Scheduled{Every: "day", Hour: 6}, "2026-10-08 05:59", "2026-10-08 06:00"},
		{Scheduled{Every: "day", Hour: 6}, "2026-10-08 06:00", "2026-10-09 06:00"},
		{Scheduled{Every: "day", Hour: 0}, "2026-12-31 12:00", "2027-01-01 00:00"},
		{Scheduled{Every: "week", Weekday: 1, Hour: 6}, "2026-10-08 12:00", "2026-10-12 06:00"},
		{Scheduled{Every: "week", Weekday: 4, Hour: 6}, "2026-10-08 05:00", "2026-10-08 06:00"},
		{Scheduled{Every: "week", Weekday: 4, Hour: 6}, "2026-10-08 07:00", "2026-10-15 06:00"},
		{Scheduled{Every: "month", Day: 1, Hour: 23}, "2026-10-08 12:00", "2026-11-01 23:00"},
		{Scheduled{Every: "month", Day: 28, Hour: 0}, "2026-02-28 00:00", "2026-03-28 00:00"},
	} {
		if got := c.r.next(at(c.from)); !got.Equal(at(c.want)) {
			t.Errorf("%s from %s is made next at %s, and should be at %s", c.r.When(), c.from, got.Format("2006-01-02 15:04"), c.want)
		}
	}
	made := Scheduled{Every: "day", Hour: 6, Created: at("2026-10-08 07:00")}
	if made.due(at("2026-10-08 23:00")) || !made.due(at("2026-10-09 06:00")) {
		t.Error("a report set up after today's hour is due today, or is not due at tomorrow's")
	}
	made.Last = at("2026-10-09 06:00")
	if made.due(at("2026-10-09 06:01")) || !made.due(at("2026-10-12 09:00")) {
		t.Error("a report just made is due again at once, or one that missed days is not due")
	}
	made.Off = true
	if made.due(at("2026-10-12 09:00")) {
		t.Error("a report that is turned off is due")
	}
}

// What is carried into a database from a backup leaves out what a report
// made when the report, or its account, is not there any more.
func TestARestoreLeavesOutWhatNoReportOwns(t *testing.T) {
	now := time.Now()
	e := &wholePortal{}
	e.Accounts = map[string]*Account{
		"ann": {Name: "ann", Reports: []Scheduled{{ID: "aaaaaaaaaaaa", Name: "Weekly", Page: "/patches"}}},
		"bob": {Name: "bob"},
	}
	e.Sessions = map[string]*session{}
	e.Results = []reportResult{
		{Report: "aaaaaaaaaaaa", Account: "ann", Made: now, Lines: 1},
		{Report: "bbbbbbbbbbbb", Account: "ann", Made: now, Lines: 2},  // of a report that is gone
		{Report: "aaaaaaaaaaaa", Account: "bob", Made: now, Lines: 3},  // of a report that is another's
		{Report: "cccccccccccc", Account: "gone", Made: now, Lines: 4}, // of an account that is gone
	}
	e.tidy()
	if len(e.Results) != 1 || e.Results[0].Lines != 1 {
		t.Errorf("of four results, one of them its report's own, a restore keeps: %+v", e.Results)
	}
	if b := e.batch(); len(b.results) != 1 || b.results[0].keep != 0 {
		t.Errorf("what is written for it: %+v", b.results)
	}
}

// A report is set up, made as its owner would be shown the page, kept,
// listed and downloaded; it holds what its owner may see and nothing else;
// and what it made is for those who may see the page it is of.
func TestScheduledReports(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for i := 0; i < 5; i++ {
		tok, _ := s.p.NewEnrollToken()
		if _, _, err := s.p.Enroll(tok, fmt.Sprintf("rack-%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	omar := s.account("omar", "operator")
	vera := s.account("vera", "viewer")
	of := func(who string) []Scheduled {
		s.p.mu.Lock()
		defer s.p.mu.Unlock()
		return append([]Scheduled(nil), s.p.accounts[who].Reports...)
	}
	form := func(name, of, every string) url.Values {
		return url.Values{"name": {name}, "of": {of}, "every": {every}, "weekday": {"1"}, "day": {"1"}, "hour": {"6"}, "keep": {"2"}}
	}

	_, page := omar.get("/reports")
	if !strings.Contains(page, `action="/reports"`) || !strings.Contains(page, `<option value="/|">Everything on the Devices page</option>`) || !strings.Contains(page, ">Reports</a>") {
		t.Error("the Reports page does not offer an operator a new report of the Devices page, or is not in the menu")
	}
	if _, page := vera.get("/reports"); strings.Contains(page, `action="/reports"`) {
		t.Error("a role that only reads reports is offered a new one")
	}
	// A view of his is something a report can be of.
	if status, _ := omar.post("/account/views", url.Values{"name": {"The racks"}, "page": {"/"}, "query": {"q=rack-0"}}); status != 303 {
		t.Fatalf("saving a view: %d", status)
	}
	if _, page := omar.get("/reports"); !strings.Contains(page, `<option value="/|q=rack-0">Your view &#34;The racks&#34; of the Devices page</option>`) {
		t.Error("a saved view is not offered as what a report can be of")
	}
	if status, body := omar.post("/reports", form("Racks, daily", "/|q=rack-0", "day")); status != 303 {
		t.Fatalf("setting up a report: %d %s", status, text.Clip(body, 300))
	}
	mine := of("omar")
	if len(mine) != 1 || mine[0].Page != "/" || mine[0].Query != "q=rack-0" || mine[0].Every != "day" || mine[0].Hour != 6 || mine[0].Keep != 2 || mine[0].ID == "" {
		t.Fatalf("the report that was set up: %+v", mine)
	}
	id := mine[0].ID

	// Made now: the spreadsheet of the five racks, as the Devices page's
	// own spreadsheet would be.
	if status, body := omar.post("/reports/"+id+"/now", nil); status != 303 {
		t.Fatalf("making a report now: %d %s", status, text.Clip(body, 300))
	}
	_, page = omar.get("/reports")
	link := regexp.MustCompile(`href="(/reports/` + id + `/made/[0-9]+)"`).FindStringSubmatch(page)
	if link == nil || !strings.Contains(page, "5 lines") {
		t.Fatalf("the page does not list what the report made, with its five lines: %s", text.Clip(page[max(strings.Index(page, "<table"), 0):], 900))
	}
	status, sheet := omar.get(link[1])
	_, direct := omar.get("/devices.csv?q=rack-0")
	if status != 200 || sheet != direct || strings.Count(sheet, "\n") != 6 || !strings.Contains(sheet, "rack-04") {
		t.Errorf("what the report made is not the page's own spreadsheet: %d, %d lines", status, strings.Count(sheet, "\n"))
	}
	// Another account that may see the Devices page may have it too.
	if status, got := vera.get(link[1]); status != 200 || got != sheet {
		t.Errorf("a viewer was not given what a report of the Devices page made: %d", status)
	}
	if _, page := vera.get("/reports"); !strings.Contains(page, "Racks, daily") || !strings.Contains(page, link[1]) || strings.Contains(page, "/reports/"+id+"/remove") {
		t.Error("a viewer does not see another's report with what it made, or is offered to remove it")
	}

	// It keeps the newest two.
	for i := 0; i < 3; i++ {
		if !s.p.runReport("omar", id, time.Now().Add(-time.Duration(3-i)*time.Hour)) {
			t.Fatal("making the report again kept nothing")
		}
	}
	kept, _ := s.p.store.reportResults([]string{id})
	if len(kept[id]) != 2 || !kept[id][0].Made.After(kept[id][1].Made) || time.Since(kept[id][0].Made) > time.Minute {
		t.Errorf("a report that keeps two has %d, newest first: %+v", len(kept[id]), kept[id])
	}

	// A role without the Inventory cannot have a report of it made, cannot
	// download one, and is not shown one.
	if err := s.p.SaveRole(builtIn, true, "narrow", "", map[string]string{areaDevices: levelRead, areaReports: levelWrite, areaKeys: levelWrite}); err != nil {
		t.Fatal(err)
	}
	nina := s.account("nina", "narrow")
	if status, _ := nina.post("/reports", form("Hardware", "/inventory|", "day")); status != 403 || len(of("nina")) != 0 {
		t.Errorf("a report of a page its maker may not see: %d, %d reports", status, len(of("nina")))
	}
	if status, _ := omar.post("/reports", form("Hardware", "/inventory|", "week")); status != 303 {
		t.Fatalf("an operator's report of the inventory: %d", status)
	}
	hardware := of("omar")[1].ID
	if !s.p.runReport("omar", hardware, time.Now()) {
		t.Fatal("the report of the inventory kept nothing")
	}
	made, _ := s.p.store.reportResults([]string{hardware})
	address := fmt.Sprintf("/reports/%s/made/%d", hardware, made[hardware][0].Made.UnixMicro())
	if status, _ := omar.get(address); status != 200 {
		t.Errorf("its owner downloading the report of the inventory: %d", status)
	}
	if status, _ := nina.get(address); status != 403 {
		t.Errorf("a role without the Inventory downloading a report of it: %d", status)
	}
	if _, page := nina.get("/reports"); strings.Contains(page, "Hardware") || !strings.Contains(page, "Racks, daily") {
		t.Error("a role without the Inventory is shown a report of it, or not shown one of the devices")
	}

	// An owner who may no longer see the page gets a report that says so
	// and holds nothing.
	if err := s.p.ChangeAccount(builtIn, "omar", "role", "narrow"); err != nil {
		t.Fatal(err)
	}
	if s.p.runReport("omar", hardware, time.Now()) {
		t.Error("a report was kept of a page its owner may no longer see")
	}
	if r := of("omar")[1]; !strings.Contains(r.Problem, "may no longer see that page") || r.Last.IsZero() {
		t.Errorf("the report of an owner who lost the permission says: %+v", r)
	}
	if again, _ := s.p.store.reportResults([]string{hardware}); len(again[hardware]) != 1 {
		t.Errorf("the report now has %d results, and should still have the one from before", len(again[hardware]))
	}
	// And one whose account is disabled, the same.
	if err := s.p.ChangeAccount(builtIn, "omar", "disable", ""); err != nil {
		t.Fatal(err)
	}
	if s.p.runReport("omar", id, time.Now()) || !strings.Contains(of("omar")[0].Problem, "can no longer sign in") {
		t.Errorf("the report of a disabled account: %q", of("omar")[0].Problem)
	}
	if err := s.p.ChangeAccount(builtIn, "omar", "enable", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.p.ChangeAccount(builtIn, "omar", "role", "operator"); err != nil {
		t.Fatal(err)
	}
	// Changing the account ended his visit.
	omar = s.signIn(url.Values{"name": {"omar"}, "token": {"omar-password-12345"}})

	// The scheduler's pass makes what is due and nothing else.
	s.p.mu.Lock()
	reports := s.p.accounts["omar"].Reports
	reports[0].Last, reports[0].Problem = time.Now().Add(-48*time.Hour), ""
	reports[1].Last = time.Now()
	s.p.saveAccounts()
	s.p.done()
	before, _ := s.p.store.reportResults([]string{id, hardware})
	s.p.runReports(time.Now())
	after, _ := s.p.store.reportResults([]string{id, hardware})
	if !after[id][0].Made.After(before[id][0].Made) || len(after[hardware]) != len(before[hardware]) {
		t.Error("the scheduler's pass did not make the report that was due, or made the one that was not")
	}

	// Turned off, it is not due; removed, what it made goes with it.
	if status, _ := omar.post("/reports/"+id+"/off", nil); status != 303 || !of("omar")[0].Off {
		t.Errorf("turning a report off: %d", status)
	}
	if status, _ := vera.post("/reports/"+id+"/remove", nil); status != 403 {
		t.Errorf("a role that only reads removing a report: %d", status)
	}
	if status, _ := nina.post("/reports/"+id+"/remove", nil); status != 404 || len(of("omar")) != 2 {
		t.Errorf("another account removing a report that is not its own: %d", status)
	}
	if status, _ := omar.post("/reports/"+id+"/remove", nil); status != 303 || len(of("omar")) != 1 {
		t.Errorf("removing a report: %d, %d left", status, len(of("omar")))
	}
	if gone, _ := s.p.store.reportResults([]string{id}); len(gone[id]) != 0 {
		t.Errorf("a removed report left %d of what it made", len(gone[id]))
	}
	if status, _ := omar.get(link[1]); status != 404 {
		t.Errorf("what a removed report made is still handed out: %d", status)
	}
	// An admin may remove anybody's.
	if status, _ := s.account("the-admin", "admin").post("/reports/"+hardware+"/remove", nil); status != 303 || len(of("omar")) != 0 {
		t.Errorf("an admin removing another's report: %d", status)
	}

	// What is refused, and that it sets nothing up.
	for what, f := range map[string]url.Values{
		"no name":                    form("  ", "/|", "day"),
		"a page with no spreadsheet": form("x", "/tags|", "day"),
		"a schedule that is not one": form("x", "/|", "hourly"),
		"an hour that is not one":    {"name": {"x"}, "of": {"/|"}, "every": {"day"}, "hour": {"24"}},
		"no hour":                    {"name": {"x"}, "of": {"/|"}, "every": {"day"}},
		"a day no month has":         {"name": {"x"}, "of": {"/|"}, "every": {"month"}, "day": {"31"}, "hour": {"6"}},
		"keeping too many":           {"name": {"x"}, "of": {"/|"}, "every": {"day"}, "hour": {"6"}, "keep": {"1000"}},
	} {
		if status, _ := omar.post("/reports", f); status != 400 {
			t.Errorf("%s was answered %d and should be refused with 400", what, status)
		}
	}
	if len(of("omar")) != 0 {
		t.Errorf("a refused report was set up: %+v", of("omar"))
	}
	token := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	if status, _ := token.post("/reports", form("x", "/|", "day")); status != 400 {
		t.Errorf("the administrator token, which is no account, set up a report: %d", status)
	}
	if _, page := token.get("/reports"); strings.Contains(page, `action="/reports"`) {
		t.Error("the administrator token is offered a new report")
	}
}
