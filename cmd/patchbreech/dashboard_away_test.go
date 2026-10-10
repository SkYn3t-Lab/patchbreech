// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// awayStore is a store whose database does not answer what the Dashboard
// page asks of it: after a wait, with an error or with nothing.
type awayStore struct {
	store
	wait time.Duration
	err  error
}

func (a awayStore) numbers(from, to string, tags bool) ([]dayNumber, error) {
	time.Sleep(a.wait)
	return nil, a.err
}

func (a awayStore) vulnCounts() (vulnTotals, error) {
	time.Sleep(a.wait)
	return vulnTotals{By: map[string]int{}}, a.err
}

// The Dashboard is the page a person lands on, and how the fleet stands is
// held in memory. With the database away it is still served: the counts
// and their links, what is pending and the tags are there, and where the
// charts would be one line says the numbers of past days could not be
// read. Only the spreadsheet, which is those numbers, is refused, in words.
func TestTheDashboardIsServedWhileTheDatabaseIsAway(t *testing.T) {
	defer logReset()
	s := newSite(t)
	admin := s.account("the-admin", "admin")
	if err := s.p.SaveTag("test", Tag{Name: "site:north"}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags("test", s.device, []string{"site:north"}); err != nil {
		t.Fatal(err)
	}
	_, whole := admin.get("/dashboard")
	if !strings.Contains(whole, `<figure class="chart">`) || strings.Contains(whole, `id="past-away"`) || strings.Contains(whole, `id="vulns-away"`) {
		t.Fatal("with the database there the page has no charts, or says something could not be read")
	}
	devices := strings.Count(whole, `href="/?of=state:`)

	was := s.p.store
	defer func() { s.p.store = was }()
	s.p.store = awayStore{store: was, err: errors.New("dial tcp: connection refused")}
	status, page := admin.get("/dashboard")
	if status != 200 {
		t.Fatalf("with the database away the page answers %d", status)
	}
	for _, kept := range []string{`<h2>Now</h2>`, `href="/?of=state:joined"><strong>2</strong><span>devices</span></a>`, `href="/?of=state:pending"`, `Work in the last seven days`,
		`id="past-away"`, `The numbers of past days could not be read just now, because the database does not answer.`,
		`<h2>What is pending</h2>`, `Pending by kind of update`, `<header>By system</header>`, `<header>Most pending</header>`,
		`The tags of the group site <span class="count">1</span>`, `<a href="/?tag=site%3anorth">site:north</a>`, `How it has gone could not be read just now.`, `</html>`} {
		if !strings.Contains(page, kept) {
			t.Errorf("with the database away the page lacks %q", kept)
		}
	}
	for _, gone := range []string{`<figure class="chart">`, `class="chips ranges"`, `/dashboard.csv`, `No day of these`, `No number of these days is kept`} {
		if strings.Contains(page, gone) {
			t.Errorf("with the database away the page still holds %q", gone)
		}
	}
	if n := strings.Count(page, `href="/?of=state:`); n != devices || n < 6 {
		t.Errorf("with the database away the page has %d counts that lead to their devices, and %d with it there", n, devices)
	}
	if status, body := admin.get("/dashboard.csv"); status != 503 || !strings.Contains(body, "could not be read just now") {
		t.Errorf("the spreadsheet of numbers nobody could read answers %d: %q", status, body)
	}
	// The addresses the page had before lead to it as ever.
	if status, _ := admin.get("/overview"); status != 308 {
		t.Errorf("/overview answers %d", status)
	}
}

// A database that is slow is the same to the page as one that is away:
// the page waits dashLimit for everything it asks together, far less than
// the server gives a page, and then is served without what did not come.
func TestTheDashboardDoesNotWaitForASlowDatabase(t *testing.T) {
	defer logReset()
	s := newSite(t)
	admin := s.account("the-admin", "admin")
	was, limit := s.p.store, dashLimit
	defer func() { s.p.store, dashLimit = was, limit }()
	dashLimit = 150 * time.Millisecond
	s.p.store = awayStore{store: was, wait: 2 * time.Second}

	began := time.Now()
	status, page := admin.get("/dashboard")
	took := time.Since(began)
	if status != 200 || took > 1500*time.Millisecond {
		t.Fatalf("with a database that takes two seconds the page answers %d after %s", status, took)
	}
	if !strings.Contains(page, `id="past-away"`) || !strings.Contains(page, `id="vulns-away"`) || !strings.Contains(page, `<strong>?</strong>`) {
		t.Error("the page does not say that the past days and the vulnerabilities could not be read")
	}
	if !strings.Contains(page, `<span>devices</span>`) || !strings.Contains(page, `<h2>What is pending</h2>`) || !strings.Contains(page, `</html>`) {
		t.Error("the page is not whole without them")
	}
	began = time.Now()
	if status, _ := admin.get("/dashboard.csv"); status != 503 || time.Since(began) > 1500*time.Millisecond {
		t.Errorf("the spreadsheet answers %d after %s", status, time.Since(began))
	}
	// Let what was asked of the store end before the store is put back.
	time.Sleep(2 * time.Second)
}

// When the vulnerabilities cannot be counted now, what was last written of
// them for today stays in the numbers of the day; everything else of today
// is as things stand.
func TestDashTodayKeepsTheVulnerabilitiesItCouldNotCount(t *testing.T) {
	now := time.Now()
	days := dashDays(now, 30)
	today := numberDay(now)
	devices := []Device{{ID: "a", Name: "alpha", LastSeen: now, Report: &Report{OS: "linux", Arch: "amd64", Interval: 3600}}}
	written := []dayNumber{{today, "", "devices", 7}, {today, "", "vulns", 12}, {today, "", "vulns:critical", 3}, {today, "", "vuln_devices", 4}, {today, "", "installed", 5}}
	got := func(rows []dayNumber) map[string]int64 {
		out := map[string]int64{}
		for _, r := range rows {
			if r.Day == today && r.Scope == "" {
				out[r.Name] = r.Value
			}
		}
		return out
	}
	without := got(dashToday(written, days, now, devices, vulnTotals{By: map[string]int{}}, false))
	if without["devices"] != 1 || without["vulns"] != 12 || without["vulns:critical"] != 3 || without["vuln_devices"] != 4 || without["installed"] != 5 {
		t.Errorf("today, with the vulnerabilities not counted: %v", without)
	}
	with := got(dashToday(written, days, now, devices, vulnTotals{Vulns: 2, Devices: 1, By: map[string]int{"critical": 2}}, true))
	if with["devices"] != 1 || with["vulns"] != 2 || with["vulns:critical"] != 2 || with["vuln_devices"] != 1 || with["installed"] != 5 {
		t.Errorf("today, with the vulnerabilities counted: %v", with)
	}
}
