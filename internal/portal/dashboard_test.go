// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/csv"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The Dashboard is one page with one entry in the menu and no tabs: how
// things stand now first, then how they have gone, then what is pending
// and the tags, and it runs no script.
func TestTheDashboardIsOnePageInItsOrder(t *testing.T) {
	defer logs.Reset()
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
	defer logs.Reset()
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
	defer logs.Reset()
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

// A device that reported and then stopped is said in one way wherever a
// person reads it: "stopped reporting", in its line of the Devices list,
// in the sentence above that list, and in the Dashboard's count and the
// list that count leads to. What a line holds for it is another matter:
// the value "not reporting" is what the counts compare against and what
// the spreadsheet's state column gives other programs, and it stays. Who
// changes that value changes what the spreadsheet says.
func TestADeviceThatStoppedReportingIsSaidInOneWay(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.account("the-admin", "admin")
	if _, page := admin.get("/"); strings.Contains(page, "stopped reporting") || strings.Contains(page, "not reporting") {
		t.Fatal("a site whose devices have just reported says one of them has stopped")
	}
	// The first device last reported three days ago, far past two of its
	// scans.
	s.p.mu.Lock()
	s.p.devices[s.device].LastSeen = time.Now().Add(-72 * time.Hour)
	name := s.p.devices[s.device].Name
	s.p.done()

	_, page := admin.get("/")
	if !strings.Contains(page, `<span class="label warn">stopped reporting</span>`) || !strings.Contains(page, "1 device has stopped reporting.") {
		t.Error("the Devices list does not say in its line and in its sentence that the device has stopped reporting")
	}
	if strings.Contains(page, "not reporting") {
		t.Error("the Devices list also says it in other words")
	}
	_, dash := admin.get("/dashboard")
	if !strings.Contains(dash, `href="/?of=state:silent"><strong>1</strong><span>stopped reporting</span></a>`) || strings.Contains(dash, "not reporting") || strings.Contains(dash, "gone silent") {
		t.Error("the Dashboard does not count it in the same words, or says it in others too")
	}
	if _, list := admin.get("/?of=state:silent"); strings.Count(list, `<td class="name"><a href="/devices/`) != 1 || !strings.Contains(list, `<span class="label warn">stopped reporting</span>`) {
		t.Error("the count does not lead to that one device, said the same way")
	}

	// "Reporting" means reporting now, everywhere. The device that stopped
	// is counted as that alone: reporting, stopped and waiting are every
	// device, and what its last report said is in no other count, neither
	// up to date nor pending, since nobody knows it to be so any more.
	devices, now := s.p.Devices(), time.Now()
	o := buildOverview(devices, nil, 0, now)
	before := buildOverview(func() []Device {
		all := append([]Device(nil), devices...)
		for i := range all {
			all[i].LastSeen = now
		}
		return all
	}(), nil, 0, now)
	if o.Silent != 1 || o.Reporting != before.Reporting-1 || o.Reporting+o.Silent+o.Waiting != o.Devices || before.Pending == 0 ||
		o.Current > o.Reporting || o.Pending != before.Pending-1 || o.Updates >= before.Updates {
		t.Errorf("with one device stopped the page counts %+v, and with none %+v", o, before)
	}
	want := map[string]int{"state:joined": o.Devices, "state:reporting": o.Reporting, "state:silent": 1, "state:waiting": o.Waiting,
		"state:current": o.Current, "state:pending": o.Pending, "state:security": o.Security, "state:restart": o.Restart}
	for of, n := range want {
		ids, _, ok := s.p.devicesOf(of)
		if !ok || len(ids) != n || ids[s.device] != (of == "state:joined" || of == "state:silent") {
			t.Errorf("the devices of %s: %d, the stopped one among them %v; the page counts %d", of, len(ids), ids[s.device], n)
		}
	}
	reporting := strconv.Itoa(o.Reporting)
	for _, said := range []string{`<span>up to date, of ` + reporting + ` reporting</span>`, `<meter min="0" max="` + reporting + `"`,
		`<span class="series ok">reporting <strong>` + reporting + `</strong></span>`, `<span class="series danger">stopped reporting <strong>1</strong></span>`,
		`<span class="series plain">devices <strong>` + strconv.Itoa(o.Devices) + `</strong></span>`} {
		if !strings.Contains(dash, said) {
			t.Errorf("the Dashboard lacks %q", said)
		}
	}
	// The numbers kept of the day count the same way, and say that they do.
	kept := map[string]int64{}
	for _, r := range gauges(devices, s.p.vulnTotals(), now) {
		if r.Scope == "" {
			kept[r.Name] = r.Value
		}
	}
	if kept["reporting"] != int64(o.Reporting) || kept["silent"] != 1 || kept["devices"] != int64(o.Devices) || kept["current"] != int64(o.Current) ||
		kept["updates"] != int64(o.Updates) || kept[gaugeReportingOnly] != 1 {
		t.Errorf("the numbers kept of the day: %v, and the page counts %+v", kept, o)
	}

	// The spreadsheet keeps the value.
	status, body := admin.get("/devices.csv")
	lines, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if status != 200 || err != nil || len(lines) < 2 || len(lines[0]) < 5 || lines[0][4] != "state" {
		t.Fatalf("the spreadsheet of devices: %d, %v, %v", status, err, lines)
	}
	states := map[string]string{}
	for _, l := range lines[1:] {
		states[l[0]] = l[4]
	}
	if states[name] != "not reporting" {
		t.Errorf("the spreadsheet's state of %s is %q; other programs read \"not reporting\" there", name, states[name])
	}
	for device, state := range states {
		if device != name && state != "" {
			t.Errorf("the spreadsheet says %q of %s, which reports", state, device)
		}
	}
}
