// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The Dashboard is one page with one entry in the menu and no tabs: how
// things stand now first, then how they have gone, then what is pending
// and the tags, and it runs no script.
func TestTheDashboardIsOnePageInItsOrder(t *testing.T) {
	defer logReset()
	s := newSite(t)
	status, page := s.account("the-viewer", "viewer").get("/dashboard")
	if status != 200 {
		t.Fatalf("the page: %d", status)
	}
	at := -1
	for _, part := range []string{`<h1>Dashboard</h1>`, `id="now"`, `<strong>2</strong><span>devices</span>`, `Work in the last seven days`, `id="over-time"`, `>30 days</a>`,
		`for the charts, and for how each tag has gone`, `<header>Patched over time</header>`, `<header>Exposure</header>`, `<header>Pending over time</header>`, `<header>The fleet</header>`,
		`id="time-to-patch"`, `<header>Work done</header>`, `id="pending-now"`, `Pending by kind of update`, `<header>By system</header>`, `<header>Most pending</header>`, `id="by-tag"`, `</html>`} {
		next := strings.Index(page, part)
		if next < 0 {
			t.Errorf("the page lacks %q", part)
			continue
		}
		if next < at {
			t.Errorf("%q is not where the page's order puts it", part)
		}
		at = next
	}
	for _, gone := range []string{`class="tabs"`, `>Overview</a>`, `>Dashboards</a>`, `href="/overview`, `href="/dashboards`, `action="/overview`, `action="/dashboards`, "<script"} {
		if strings.Contains(page, gone) {
			t.Errorf("the page still holds %q", gone)
		}
	}
	if n := strings.Count(page, `aria-current="page"`); n != 1 {
		t.Errorf("%d entries of the menu are marked as the page shown", n)
	}
}

// The page was two. Whoever asks at either of their addresses, or for the
// spreadsheet at its old one, is sent to the one page with what they
// asked, and whoever may not read the page is refused there as before.
func TestTheOldAddressesLeadToTheDashboard(t *testing.T) {
	defer logReset()
	s := newSite(t)
	if err := s.p.SaveRole(builtIn, true, "no-overview", "", map[string]string{areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	may, mayNot := s.account("the-viewer", "viewer"), s.account("the-other", "no-overview")
	for from, to := range map[string]string{
		"/overview": "/dashboard", "/overview?by=site": "/dashboard?by=site", "/dashboards": "/dashboard", "/dashboards?days=90&by=ring": "/dashboard?days=90&by=ring",
		"/dashboards.csv?days=365": "/dashboard.csv?days=365",
	} {
		resp, err := may.client.Get(may.base + from)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusPermanentRedirect || resp.Header.Get("Location") != to {
			t.Errorf("%s answers %d and leads to %q, want %q", from, resp.StatusCode, resp.Header.Get("Location"), to)
		}
		if status, _ := may.get(to); status != 200 {
			t.Errorf("%s answers %d", to, status)
		}
		if status, _ := mayNot.get(from); status != 403 {
			t.Errorf("%s answers %d to someone who may not read the page", from, status)
		}
		if status, _ := mayNot.get(to); status != 403 {
			t.Errorf("%s answers %d to someone who may not read the page", to, status)
		}
	}
	// Whoever may not see the devices but may see this page lands on it.
	if err := s.p.SaveRole(builtIn, true, "counts-only", "", map[string]string{areaOverview: levelRead}); err != nil {
		t.Fatal(err)
	}
	resp, err := s.account("the-counter", "counts-only").client.Get(s.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Location") != "/dashboard" {
		t.Errorf("someone who reads this page alone lands on %q", resp.Header.Get("Location"))
	}
}

// A view kept of the Overview page is a view of the Dashboard: offered on
// it and leading to it. A view of the Dashboard keeps the group and a
// length of time that is not the one the page shows anyway.
func TestAViewOfTheOverviewIsAViewOfTheDashboard(t *testing.T) {
	defer logReset()
	s := newSite(t)
	v := s.account("the-viewer", "viewer")
	if err := s.p.SaveView("the-viewer", "By site", "/overview", "by=site"); err != nil {
		t.Fatal(err)
	}
	if _, page := v.get("/dashboard?by=site"); !strings.Contains(page, `<a class="chip on" href="/dashboard?by=site"`) {
		t.Error("a view kept of the Overview page is not offered on the Dashboard, or does not lead to it")
	}
	if _, account := v.get("/account"); !strings.Contains(account, `/dashboard?by=site`) || strings.Contains(account, `href="/overview`) {
		t.Error("the account page does not lead the view to the Dashboard")
	}
	if err := s.p.SaveView("the-viewer", "A quarter by site", "/dashboard", "days=90&by=site&from=3"); err != nil {
		t.Fatal(err)
	}
	if _, page := v.get("/dashboard?days=90&by=site"); !strings.Contains(page, `<a class="chip on" href="/dashboard?by=site&amp;days=90"`) {
		t.Error("a view of the Dashboard does not keep its group and its length of time")
	}
	for _, days := range []string{"30", "7", "many"} {
		if got := viewQuery("/dashboard", url.Values{"days": {days}}); got != "" {
			t.Errorf("a view keeps the length of time %q as %q", days, got)
		}
	}
}

// The tags of a group are listed once each: the ones a reporting device
// carries now in their order, with how each has gone when that was kept,
// and after them the ones that had a device in the days shown and have
// none now.
func TestDashTagRows(t *testing.T) {
	now := []overviewCount{{Name: "site:paris", Updates: 6, Devices: 2}, {Name: "site:berlin", Updates: 4, Devices: 4, Security: 1}}
	past := []dashTag{{Name: "site:berlin", Devices: 4, Was: "25%"}, {Name: "site:gone", Devices: 3, Was: "50%"}}
	rows := dashTagRows(now, past)
	if len(rows) != 3 {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if rows[0].Name != "site:paris" || rows[0].Updates != 6 || rows[0].Past != nil {
		t.Errorf("a tag with nothing kept: %+v", rows[0])
	}
	if rows[1].Name != "site:berlin" || rows[1].Security != 1 || rows[1].Past == nil || rows[1].Past.Was != "25%" {
		t.Errorf("a tag with both: %+v", rows[1])
	}
	if rows[2].Name != "site:gone" || rows[2].Devices != 0 || rows[2].Past == nil || rows[2].Past.Was != "50%" {
		t.Errorf("a tag no reporting device carries now: %+v", rows[2])
	}
	if len(dashTagRows(nil, nil)) != 0 {
		t.Error("no tags make rows")
	}
}
