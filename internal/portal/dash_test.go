// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/csv"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestNiceTop(t *testing.T) {
	for v, want := range map[float64]float64{0: 1, 0.4: 1, 1: 1, 1.5: 2, 2: 2, 3: 5, 5: 5, 6: 10, 10: 10, 11: 20, 47: 50, 99: 100, 101: 200, 4999: 5000, 5001: 10000, 300000: 500000} {
		if got := niceTop(v); got != want {
			t.Errorf("the scale that holds %v ends at %v, want %v", v, got, want)
		}
	}
}

func TestDashDays(t *testing.T) {
	// Across a change of the clocks and the end of a year.
	got := dashDays(time.Date(2027, 1, 1, 0, 30, 0, 0, time.Local), 3)
	if strings.Join(got, " ") != "2026-12-30 2026-12-31 2027-01-01" {
		t.Errorf("the three days that end on the first of the year: %v", got)
	}
	if got := dashDays(time.Now(), 365); len(got) != 365 || got[364] != numberDay(time.Now()) {
		t.Errorf("a year of days is %d long and ends on %s", len(got), got[len(got)-1])
	}
}

// TestLineChartBreaksWhereNothingWasCounted holds a line to being drawn
// only over days that have a value: a stretch of them as one line, a lone
// one as a point, and nothing across the days between.
func TestLineChartBreaksWhereNothingWasCounted(t *testing.T) {
	days := dashDays(time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local), 10)
	s := dashSeries{Label: "up to date", Class: "ok", Values: make([]float64, 10), Has: make([]bool, 10)}
	for i, v := range map[int]float64{0: 0, 1: 50, 2: 100, 5: 25, 8: 100, 9: 150} {
		s.Values[i], s.Has[i] = v, true
	}
	c := lineChart("said", days, 100, "%", s)
	if c.Empty || len(c.Lines) != 1 {
		t.Fatalf("the chart: %+v", c)
	}
	line := c.Lines[0]
	if len(line.Segments) != 2 || len(line.Dots) != 1 {
		t.Fatalf("%d stretches and %d lone points, want 2 and 1: %+v", len(line.Segments), len(line.Dots), line)
	}
	// Nothing is at the foot, all at the top, half between; the first day
	// at the left edge, the last at the right; more than all is held to the top.
	if line.Segments[0] != "46,188 119.6,100 193.1,12" {
		t.Errorf("the first stretch is drawn %q", line.Segments[0])
	}
	if line.Segments[1] != "634.4,12 708,12" {
		t.Errorf("the last stretch is drawn %q", line.Segments[1])
	}
	if line.Dots[0].X != "413.8" || line.Dots[0].Y != "144" {
		t.Errorf("the lone day is drawn at %s,%s", line.Dots[0].X, line.Dots[0].Y)
	}
	if line.Last != "150%" {
		t.Errorf("the latest value is said as %q", line.Last)
	}
	if len(c.Scale) != 3 || c.Scale[0].Label != "0%" || c.Scale[1].Label != "50%" || c.Scale[2].Label != "100%" {
		t.Errorf("the scale: %+v", c.Scale)
	}
	if len(c.Days) != 3 || c.Days[0].Label != "1 Oct" || c.Days[2].Label != "10 Oct" {
		t.Errorf("the days under it: %+v", c.Days)
	}

	// A scale nobody gave ends at a round number that holds everything.
	if c := lineChart("said", days, 0, "", dashSeries{Values: s.Values, Has: s.Has}); c.Scale[2].Label != "200" {
		t.Errorf("the scale that holds 150 ends at %s", c.Scale[2].Label)
	}
	// No value on any day is an empty chart.
	if c := lineChart("said", days, 0, "", dashSeries{Values: make([]float64, 10), Has: make([]bool, 10)}); !c.Empty {
		t.Error("a chart with no value on any day does not say it is empty")
	}
	// One day alone is drawn in the middle.
	if c := lineChart("said", days[:1], 100, "%", dashSeries{Values: []float64{50}, Has: []bool{true}}); len(c.Lines[0].Dots) != 1 || c.Lines[0].Dots[0].X != "377" {
		t.Errorf("one day alone: %+v", c.Lines[0])
	}
}

func TestBarChartStacksItsLayers(t *testing.T) {
	days := dashDays(time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local), 4)
	counted := []bool{true, true, false, true}
	c := barChart("said", days, "",
		dashSeries{"installed", "ok", []float64{6, 0, 9, 2}, counted},
		dashSeries{"failed to install", "danger", []float64{4, 0, 9, 0}, counted})
	if c.Empty || len(c.Bars) != 3 {
		t.Fatalf("%d bars, want 3 (two on the first day, one on the last): %+v", len(c.Bars), c.Bars)
	}
	// The scale ends at 10: six of it from the foot, and four upon that.
	first, second := c.Bars[0], c.Bars[1]
	if first.Y != "82.4" || first.H != "105.6" || second.Y != "12" || second.H != "70.4" || first.X != second.X {
		t.Errorf("the first day's two bars: %+v and %+v", first, second)
	}
	if first.Say != "7 Oct: 6 installed" || second.Say != "7 Oct: 4 failed to install" {
		t.Errorf("what the bars say: %q, %q", first.Say, second.Say)
	}
	if c.Lines[0].Last != "8 in all" || c.Lines[1].Last != "4 in all" {
		t.Errorf("the sums: %q and %q", c.Lines[0].Last, c.Lines[1].Last)
	}
	if c := barChart("said", days, "", dashSeries{"installed", "ok", make([]float64, 4), counted}); !c.Empty || c.Lines[0].Last != "0 in all" {
		t.Errorf("a chart of days nothing happened on: %+v", c)
	}
}

// dashRows are numbers of three days of a small fleet, the middle day not
// counted at all.
func dashRows(days []string) []dayNumber {
	one, three := days[len(days)-3], days[len(days)-1]
	var rows []dayNumber
	for name, v := range map[string][2]int64{
		"devices": {10, 12}, "reporting": {8, 10}, "current": {2, 9}, "secure": {4, 10}, "silent": {1, 0}, "restart": {3, 1},
		"updates": {40, 5}, "security_updates": {12, 0}, "vulns": {30, 2}, "vulns:critical": {4, 0}, "vulns:important": {6, 1}, "vuln_devices": {5, 1},
	} {
		rows = append(rows, dayNumber{one, "", name, v[0]}, dayNumber{three, "", name, v[1]})
	}
	for name, v := range map[string]int64{
		"runs:done": 7, "runs:failed": 2, "installed": 31, "install_failed": 3, "restarts": 4,
		"left:critical:1": 3, "left:critical:7": 1, "left:critical:30": 1, "left_days:critical": 40, "left_longest:critical": 28,
		"left:other:0": 2, "left_days:other": 400, "left_longest:other": 250,
	} {
		rows = append(rows, dayNumber{three, "", name, v})
	}
	rows = append(rows, dayNumber{one, "", "installed", 5}, dayNumber{one, "", "left:critical:3", 1}, dayNumber{one, "", "left_days:critical", 2}, dayNumber{one, "", "left_longest:critical", 2})
	for tag, v := range map[string][6]int64{"site:north": {4, 1, 2, 6, 6, 6}, "site:south": {4, 3, 4, 4, 2, 4}, "ring:canary": {2, 2, 2, 2, 2, 2}} {
		rows = append(rows, dayNumber{one, "tag:" + tag, "devices", v[0]}, dayNumber{one, "tag:" + tag, "current", v[1]}, dayNumber{one, "tag:" + tag, "secure", v[2]},
			dayNumber{three, "tag:" + tag, "devices", v[3]}, dayNumber{three, "tag:" + tag, "current", v[4]}, dayNumber{three, "tag:" + tag, "secure", v[5]})
	}
	// A day outside what is shown is passed over.
	return append(rows, dayNumber{"2001-01-01", "", "devices", 99})
}

func TestBuildDashboards(t *testing.T) {
	days := dashDays(time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local), 30)
	d := buildDashboards(dashRows(days), days, "site")
	if !d.Any || d.First != "2026-10-08" || d.Days != 30 {
		t.Errorf("the page begins on %q, of %d days", d.First, d.Days)
	}
	// Patched over time: 2 of 8 then, 9 of 10 now, and nothing drawn
	// across the day between.
	up := d.Patched.Lines[0]
	if up.Last != "90%" || len(up.Segments) != 0 || len(up.Dots) != 2 {
		t.Errorf("up to date: %+v", up)
	}
	if d.Patched.Lines[1].Last != "100%" {
		t.Errorf("no security fix pending: %+v", d.Patched.Lines[1])
	}
	if d.Exposure.Lines[0].Last != "2" || d.Exposure.Lines[1].Last != "1" || d.Exposure.Lines[2].Last != "1" {
		t.Errorf("exposure: %+v", d.Exposure.Lines)
	}
	if d.Pending.Lines[0].Last != "5" || d.Pending.Lines[1].Last != "0" || d.Pending.Lines[2].Last != "1" {
		t.Errorf("pending: %+v", d.Pending.Lines)
	}
	if d.Fleet.Lines[0].Last != "12" || d.Fleet.Lines[1].Last != "10" || d.Fleet.Lines[2].Last != "0" {
		t.Errorf("the fleet: %+v", d.Fleet.Lines)
	}
	if d.Work.Lines[0].Last != "36 in all" || d.Work.Lines[1].Last != "3 in all" || len(d.Work.Bars) != 3 {
		t.Errorf("work done: %+v, %d bars", d.Work.Lines, len(d.Work.Bars))
	}
	if d.RunsAll != 9 || d.Installed != 36 || d.Failed != 3 || d.Restart != 4 || len(d.Runs) != 2 || d.Runs[0] != (dashRun{"done", 7}) {
		t.Errorf("the work: %d runs %+v, %d installed, %d failed, %d restarts", d.RunsAll, d.Runs, d.Installed, d.Failed, d.Restart)
	}
	// Time to patch: six critical fixes left, five within a week, 42 days
	// between them, the longest 28; and two that are no security fix.
	if len(d.Waits) != 2 || d.Left != 8 {
		t.Fatalf("%d classes and %d updates left, want 2 and 8: %+v", len(d.Waits), d.Left, d.Waits)
	}
	crit, other := d.Waits[0], d.Waits[1]
	if crit.Class != "critical" || crit.Count != 6 || crit.Soon != 5 || crit.SoonPct != 83 || crit.Mean != "7.0" || crit.Longest != 28 ||
		!sameInts(crit.Buckets, []int64{3, 1, 1, 0, 1, 0, 0}) {
		t.Errorf("critical fixes: %+v", crit)
	}
	if other.Class != "other" || other.Count != 2 || other.Soon != 0 || other.Mean != "200.0" || other.Longest != 250 || !sameInts(other.Buckets, []int64{0, 0, 0, 0, 0, 0, 2}) {
		t.Errorf("updates that are no security fix: %+v", other)
	}
	if len(d.WaitHeads) != len(crit.Buckets) || d.WaitHeads[0] != "1 day" || d.WaitHeads[6] != "longer" {
		t.Errorf("the lengths of wait: %v", d.WaitHeads)
	}
	// By tag: the group's tags alone, the one with the most devices first.
	if strings.Join(d.Groups, " ") != "ring site" || len(d.Tags) != 2 {
		t.Fatalf("groups %v, %d tags of site", d.Groups, len(d.Tags))
	}
	north, south := d.Tags[0], d.Tags[1]
	if north.Name != "site:north" || north.Devices != 6 || north.Was != "25%" || north.Now != "100%" || north.Change != "+75" || !north.Better || north.Secure != "100%" {
		t.Errorf("north: %+v", north)
	}
	if south.Name != "site:south" || south.Was != "75%" || south.Now != "50%" || south.Change != "-25" || !south.Worse || south.Spark == "" {
		t.Errorf("south: %+v", south)
	}

	// Nothing at all.
	if d := buildDashboards(nil, days, ""); d.Any || !d.Patched.Empty || !d.Work.Empty || len(d.Waits) != 0 || len(d.Tags) != 0 {
		t.Errorf("a page of no numbers: %+v", d)
	}
}

func sameInts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The page, its lengths of time, its spreadsheet, its place in the menu,
// and who it is for: whoever holds the area named overview.
func TestTheDashboardPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	v := s.account("the-viewer", "viewer")
	// A portal that has kept nothing shows today alone, as things stand:
	// its two devices, neither of which has reported.
	status, page := v.get("/dashboard")
	if status != 200 || !strings.Contains(page, `devices <strong>2</strong>`) || !strings.Contains(page, "No update left a device's list in these 30 days.") {
		t.Fatalf("the page of a portal that has kept nothing: %d", status)
	}
	if !strings.Contains(page, `<a href="/dashboard" aria-current="page">Dashboard</a>`) {
		t.Error("the page is not in the menu, or not marked as the page shown")
	}
	// What it kept of the days before today.
	days := dashDays(time.Now().AddDate(0, 0, -1), 30)
	kept := dashRows(days)
	kept = kept[:len(kept)-1]
	if err := s.p.store.noteNumbers(numberOp{numberSet, kept}); err != nil {
		t.Fatal(err)
	}
	status, page = v.get("/dashboard")
	if status != 200 {
		t.Fatalf("the page: %d", status)
	}
	for _, want := range []string{
		`<header>Patched over time</header>`, `<header>Exposure</header>`, `<header>Work done</header>`, `<header>The fleet</header>`, "Time to patch",
		`<span class="series ok">up to date <strong>`, `<span class="series second">no security fix pending <strong>`,
		`<td class="name">Critical security fixes</td>`, `<td data-label="1 day">3</td>`, `<td data-label="In a week">83%</td>`, `<td data-label="Longest">28 days</td>`,
		`<strong>36</strong><span>updates installed</span>`, `<strong>9</strong><span>runs finished</span>`,
		`The tags of the group ring <span class="count">1</span>`, `<header>Pending over time</header>`, `ring:canary`, `devices <strong>2</strong>`,
		`href="/dashboard?by=ring&amp;days=90#over-time"`, `href="/dashboard?by=site&amp;days=30#by-tag"`,
		`href="/dashboard.csv?days=30"`, `<h2>Now</h2>`, `<h2>Over time</h2>`, `<strong>2</strong><span>devices</span>`, `</html>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if n := strings.Count(page, `class="chip on"`); n != 2 {
		t.Errorf("%d choices are marked as made, want the length of time and the group", n)
	}
	// Everything drawn is drawn with numbers, and nothing carries a style
	// of its own, which the page's policy would refuse.
	if strings.Contains(page, "NaN") || strings.Contains(page, "Inf") || strings.Contains(page, "style=") || strings.Contains(page, "<script") {
		t.Error("the page holds a number that is none, a style of its own or a script")
	}
	for _, m := range regexp.MustCompile(`(?:points|x|y|cx|cy|width|height|x1|x2|y1|y2)="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		if !regexp.MustCompile(`^[0-9., -]+$`).MatchString(m[1]) {
			t.Errorf("something is drawn at %q", m[1])
		}
	}
	if strings.Count(page, "<svg") < 6 {
		t.Errorf("the page draws %d charts", strings.Count(page, "<svg"))
	}

	// Another group, another length; anything else asked for is the shortest.
	if _, page := v.get("/dashboard?by=site&days=90"); !strings.Contains(page, "The tags of the group site") || !strings.Contains(page, `no device that reports carries it now`) || !strings.Contains(page, `last counted on `) || strings.Contains(page, ` points</span>`) || // a tag no device reports with has no figure of now
		!strings.Contains(page, "these 90 days") {
		t.Error("the page by site over 90 days")
	}
	if _, page := v.get("/dashboard?days=7&by=none"); !strings.Contains(page, "these 30 days") || !strings.Contains(page, "No device that reports carries a tag in the group none, and none did in these 30 days.") {
		t.Error("a length of time there is not, and a group there is not")
	}

	// The spreadsheet: every number shown, the tags' too.
	status, body := v.get("/dashboard.csv?days=30")
	lines, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if status != 200 || err != nil || len(lines) <= len(kept) || strings.Join(lines[0], ",") != "day,of,number,value" {
		t.Fatalf("the spreadsheet: %d, %v, %d lines for %d numbers kept and today's", status, err, len(lines), len(kept))
	}
	found := map[string]string{}
	for _, l := range lines[1:] {
		found[l[0]+" "+l[1]+" "+l[2]] = l[3]
	}
	last, today := days[len(days)-1], numberDay(time.Now())
	if found[last+" every device current"] != "9" || found[last+" tag site:north devices"] != "6" || found[today+" every device devices"] != "2" {
		t.Errorf("the spreadsheet's numbers: %v", found)
	}

	// Who it is for.
	if err := s.p.SaveRole(builtIn, true, "no-overview", "", map[string]string{areaDevices: levelRead}); err != nil {
		t.Fatal(err)
	}
	n := s.account("the-other", "no-overview")
	if status, _ := n.get("/dashboard"); status != 403 {
		t.Errorf("someone who may not read the overview is answered %d", status)
	}
	if status, _ := n.get("/dashboard.csv"); status != 403 {
		t.Errorf("and for the spreadsheet %d", status)
	}
	if _, page := n.get("/"); strings.Contains(page, `href="/dashboard"`) {
		t.Error("the menu offers the page to someone who may not read it")
	}
}

// TestDashNumbersShowTodayAsItStands holds the page's numbers to what was
// kept for every day before today, and for today to how things stand now
// with what happened today as it was kept.
func TestDashNumbersShowTodayAsItStands(t *testing.T) {
	p, id, secret := numbersPortal(t)
	now := time.Now()
	days := dashDays(now, 30)
	today, before := days[29], days[28]
	// Before any device has reported there is still a device.
	rows, err := p.dashNumbers(days, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := numberOf(rows, today, "", "devices"); got != 1 {
		t.Errorf("a portal with one device says %d of today", got)
	}
	if err := p.Accept(id, secret, &model.Report{Hostname: "h", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveTag("ann", Tag{Name: "site:north"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.TagDevices("ann", []string{id}, "site:north", true); err != nil {
		t.Fatal(err)
	}
	// What was written for today a while ago is stale, and what was
	// written for the day before is how that day ended.
	p.store.noteNumbers(numberOp{numberSet, []dayNumber{
		{today, "", "devices", 77}, {today, "", "current", 0}, {today, "", "vulns:low", 9}, {today, "", "installed", 5}, {today, "", "left:low:1", 2},
		{today, "tag:site:gone", "devices", 3}, {before, "", "devices", 40}, {before, "tag:site:gone", "devices", 3},
	}})
	rows, err = p.dashNumbers(days, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []dayNumber{
		{today, "", "devices", 1}, {today, "", "current", 1}, {today, "", "vulns:low", 0}, {today, "", "installed", 5}, {today, "", "left:low:1", 2},
		{today, "tag:site:gone", "devices", -1}, {today, "tag:site:north", "devices", 1}, {before, "", "devices", 40}, {before, "tag:site:gone", "devices", 3},
	} {
		if got := numberOf(rows, want.Day, want.Scope, want.Name); got != want.Value {
			t.Errorf("%s %q %s is %d, want %d (-1: not there)", want.Day, want.Scope, want.Name, got, want.Value)
		}
	}
	for i := 1; i < len(rows); i++ {
		a, b := rows[i-1], rows[i]
		if a.Day > b.Day || a.Day == b.Day && (a.Scope > b.Scope || a.Scope == b.Scope && a.Name >= b.Name) {
			t.Errorf("the numbers are out of order or twice there: %+v before %+v", a, b)
		}
	}
	// Days that do not end today are shown as they were kept.
	old := dashDays(now.AddDate(0, 0, -1), 5)
	if rows, _ := p.dashNumbers(old, now); numberOf(rows, today, "", "devices") != -1 || numberOf(rows, before, "", "devices") != 40 {
		t.Errorf("days that end before today: %+v", rows)
	}
}

// numberOf is one number among some, or -1 when it is not among them.
func numberOf(rows []dayNumber, day, scope, name string) int64 {
	for _, r := range rows {
		if r.Day == day && r.Scope == scope && r.Name == name {
			return r.Value
		}
	}
	return -1
}

// TestEveryGaugeIsKnownAsOne holds isGauge to what gauges writes: a number
// of how things stand that it did not know would be shown stale for today.
func TestEveryGaugeIsKnownAsOne(t *testing.T) {
	p, id, secret := numbersPortal(t)
	if err := p.Accept(id, secret, &model.Report{Hostname: "h", OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"},
		Updates: []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2026-0001"}}}}); err != nil {
		t.Fatal(err)
	}
	rows := gauges(p.Devices(), p.vulnTotals(), time.Now())
	if numberOf(rows, numberDay(time.Now()), "", "vulns") != 1 || numberOf(rows, numberDay(time.Now()), "", "vulns:critical") != 1 || numberOf(rows, numberDay(time.Now()), "", "vuln_devices") != 1 {
		t.Errorf("one critical vulnerability on one device is counted as %+v", rows)
	}
	if len(rows) < 10 {
		t.Fatalf("only %d numbers of how things stand", len(rows))
	}
	for _, r := range rows {
		if r.Scope == "" && !isGauge(r.Name) {
			t.Errorf("%q is written as how things stand and is not known as that", r.Name)
		}
	}
	for _, name := range []string{"installed", "install_failed", "restarts", "runs:done", "left:critical:1", "left_days:low", "left_longest:other"} {
		if isGauge(name) {
			t.Errorf("%q is how much happened and is taken for how things stand", name)
		}
	}
}

// TestMadePast holds the made-up past to being a past: the same every
// time, of the days before today alone, with the three days nobody counted,
// no number below nothing, and parts no greater than their wholes.
func TestMadePast(t *testing.T) {
	today := time.Date(2026, 10, 8, 15, 0, 0, 0, time.Local)
	rows := madePast(today, 120, 48)
	again := madePast(today, 120, 48)
	if len(rows) != len(again) || len(rows) < 3000 {
		t.Fatalf("%d numbers, then %d", len(rows), len(again))
	}
	fleet := map[string]map[string]int64{}
	for i, r := range rows {
		if r != again[i] {
			t.Fatalf("made differently the second time: %+v and %+v", r, again[i])
		}
		if r.Value < 0 || r.Day >= "2026-10-08" || r.Day < "2026-06-10" {
			t.Errorf("%+v", r)
		}
		if r.Scope == "" {
			if fleet[r.Day] == nil {
				fleet[r.Day] = map[string]int64{}
			}
			fleet[r.Day][r.Name] = r.Value
		}
	}
	if len(fleet) != 117 {
		t.Errorf("%d days were counted, want 117 of the 120", len(fleet))
	}
	for day, n := range fleet {
		if n["reporting"] > n["devices"] || n["current"] > n["reporting"] || n["secure"] > n["reporting"] || n["current"] > n["secure"] || n["devices"] == 0 {
			t.Errorf("%s: %v", day, n)
		}
	}
	if got := fleet["2026-10-07"]["devices"]; got != 48 {
		t.Errorf("the fleet ends at %d devices, want the 48 asked for", got)
	}
	// A small fleet's past is small.
	small := map[string]int64{}
	for _, r := range madePast(today, 120, 6) {
		if r.Day == "2026-10-07" && r.Scope == "" {
			small[r.Name] = r.Value
		}
	}
	if small["devices"] != 6 || small["current"] > 6 {
		t.Errorf("a fleet of six ends as %v", small)
	}
	// The page can be made of it.
	days := dashDays(today, 365)
	d := buildDashboards(rows, days, "site")
	if !d.Any || d.First != "2026-06-10" || len(d.Patched.Lines[0].Segments) != 2 || len(d.Waits) != 5 || len(d.Tags) != 3 || d.Work.Empty {
		t.Errorf("the page of the made-up past: first %s, %d stretches, %d classes, %d tags", d.First, len(d.Patched.Lines[0].Segments), len(d.Waits), len(d.Tags))
	}
	// The rings, as the demo's page of a month, a quarter and a year shows
	// them, for a fleet of the demo's six and for a larger one: the broad
	// ring was never a quarter up to date, which is what the demo's one
	// device of its four makes it now, and the retired ring had devices
	// in each of those lengths of time and has had none for a fortnight.
	for _, size := range []int{6, 48} {
		past := madePast(today, 120, size)
		for _, length := range dashRanges {
			tags := map[string]dashTag{}
			for _, tag := range buildDashboards(past, dashDays(today, length), "ring").Tags {
				tags[tag.Name] = tag
			}
			if len(tags) != 3 || tags["ring:canary"].Devices == 0 {
				t.Fatalf("a fleet of %d over %d days has the rings %v", size, length, tags)
			}
			broad, _ := strconv.Atoi(strings.TrimSuffix(tags["ring:broad"].Was, "%"))
			if tags["ring:broad"].Was == "" || broad >= 25 {
				t.Errorf("a fleet of %d over %d days: the broad ring begins %q up to date, and the demo's is a quarter now", size, length, tags["ring:broad"].Was)
			}
			if retired := tags["ring:retired"]; !retired.Gone || retired.Devices == 0 || retired.Last != "23 Sep" {
				t.Errorf("a fleet of %d over %d days: the retired ring %+v", size, length, retired)
			}
		}
	}
}

// A day kept by a portal up to 0.69.0 counted a device that had stopped
// reporting as reporting too. The chart of the fleet draws "reporting" as
// the devices that were reporting on every day, since such a day also
// holds how many had stopped; and the page is told from which day the
// other numbers are counted that way, only when it shows days of both
// kinds.
func TestDaysKeptBeforeOnlyReportingDevicesWereCounted(t *testing.T) {
	days := dashDays(time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local), 30)
	old, mid, last := days[len(days)-3], days[len(days)-2], days[len(days)-1]
	fleet := func(day string, devices, reporting, silent int64, only bool) []dayNumber {
		rows := []dayNumber{{day, "", "devices", devices}, {day, "", "reporting", reporting}, {day, "", "silent", silent}}
		if only {
			rows = append(rows, dayNumber{day, "", gaugeReportingOnly, 1})
		}
		return rows
	}
	// Ten devices, three of them stopped, on each day: the old day says 8
	// reporting, with the three among them, and the later days say 5.
	both := append(append(fleet(old, 10, 8, 3, false), fleet(mid, 10, 5, 3, true)...), fleet(last, 10, 5, 3, true)...)
	d := buildDashboards(both, days, "")
	line := d.Fleet.Lines[1]
	if line.Label != "reporting" || line.Last != "5" || len(line.Segments) != 1 {
		t.Fatalf("the line of the devices reporting: %+v", line)
	}
	level := map[string]bool{}
	for _, point := range strings.Fields(line.Segments[0]) {
		level[strings.SplitN(point, ",", 2)[1]] = true
	}
	if len(level) != 1 {
		t.Errorf("the line is not level over three days of five devices reporting: %q", line.Segments[0])
	}
	if d.RuleFrom != dashShort(mid) {
		t.Errorf("the numbers are said to count only reporting devices from %q, want %q", d.RuleFrom, dashShort(mid))
	}
	// Days of one kind alone say nothing of it.
	if d := buildDashboards(append(fleet(mid, 10, 5, 3, true), fleet(last, 10, 5, 3, true)...), days, ""); d.RuleFrom != "" {
		t.Errorf("days all counted the new way are said to change on %q", d.RuleFrom)
	}
	if d := buildDashboards(fleet(old, 10, 8, 3, false), days, ""); d.RuleFrom != "" || d.Fleet.Lines[1].Last != "5" {
		t.Errorf("a day counted the old way alone: from %q, %s reporting", d.RuleFrom, d.Fleet.Lines[1].Last)
	}
	// The made-up past has both kinds a hundred days back and one kind
	// within a quarter, so a year's page says it and a month's does not.
	today := time.Date(2026, 10, 8, 15, 0, 0, 0, time.Local)
	past := madePast(today, 120, 48)
	if year, month := buildDashboards(past, dashDays(today, 365), ""), buildDashboards(past, dashDays(today, 30), ""); year.RuleFrom != "30 Jun" || month.RuleFrom != "" {
		t.Errorf("the made-up past changes on %q over a year and %q over a month", year.RuleFrom, month.RuleFrom)
	}
}

// Above the charts the page says one sentence at most. When the older
// days shown counted a stopped device by its last report, that is the
// sentence, and where the numbers begin and what was not counted go under
// the first chart; otherwise those two are the sentence, as one.
func TestTheDashboardSaysOneSentenceAboveItsCharts(t *testing.T) {
	for _, c := range []struct {
		late     bool
		missing  int
		ruleFrom string
		above    string
		under    string
	}{
		{false, 0, "", "", ""},
		{true, 0, "", "The numbers begin on 12 Jun.", ""},
		{false, 1, "", "1 of these days was not counted: a line stops there.", ""},
		{false, 3, "", "3 of these days were not counted: a line stops there.", ""},
		{true, 3, "", "The numbers begin on 12 Jun, and 3 days since were not counted: a line stops there.", ""},
		{true, 1, "", "The numbers begin on 12 Jun, and 1 day since was not counted: a line stops there.", ""},
		{false, 0, "9 Oct", "Before 9 Oct a device that had stopped reporting was still counted by its last report, in every figure but the chart of the fleet.", ""},
		{true, 3, "9 Oct", "Before 9 Oct a device that had stopped reporting was still counted by its last report, in every figure but the chart of the fleet.",
			"The numbers begin on 12 Jun, and 3 days since were not counted: a line stops there."},
	} {
		d := dashboards{First: "2026-06-12", Late: c.late, Missing: c.missing, RuleFrom: c.ruleFrom}
		if d.Above() != c.above || d.Under() != c.under {
			t.Errorf("late %v, %d missing, a change on %q: above %q and under %q", c.late, c.missing, c.ruleFrom, d.Above(), d.Under())
		}
		if strings.Count(d.Above(), ". ") != 0 {
			t.Errorf("more than one sentence above the charts: %q", d.Above())
		}
	}
	// A year of the made-up past is all three at once: the page of it
	// opens with the one sentence, and the rest is under the first chart.
	defer logs.Reset()
	s := newSite(t)
	today := time.Now()
	if err := s.p.store.noteNumbers(numberOp{numberSet, madePast(today, 120, 6)}); err != nil {
		t.Fatal(err)
	}
	_, page := s.account("the-viewer", "viewer").get("/dashboard?days=365")
	above := regexp.MustCompile(`(?s)id="over-time">.*?<p class="hint">([^<]*)</p>\s*<div class="dash charts">`).FindStringSubmatch(page)
	if above == nil || !strings.HasPrefix(above[1], "Before ") || strings.Count(above[1], ". ") != 0 {
		t.Fatalf("a year of the made-up past opens with %q", above)
	}
	if !regexp.MustCompile(`Up to date means everything checked, nothing pending and no restart owed\. The numbers begin on [0-9]+ [A-Z][a-z]+, and 3 days since were not counted: a line stops there\.</p>`).MatchString(page) {
		t.Error("where the numbers begin and what was not counted is not said under the first chart")
	}
	if _, month := s.account("the-other", "viewer").get("/dashboard"); regexp.MustCompile(`id="over-time">(?s).*?<p class="hint">[^<]*</p>\s*<div class="dash charts">`).MatchString(month) {
		t.Error("a month whose days were all counted, and one way, says something above its charts")
	}
}

// An update not confirmed as installed is neither installed nor failed:
// it is counted and drawn apart, in its own color, and only when there
// was one in the days shown, so a fleet that never had one sees nothing
// of it.
func TestWorkDoneShowsWhatWasNotConfirmedAsInstalled(t *testing.T) {
	days := dashDays(time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local), 30)
	rows := dashRows(days)
	if d := buildDashboards(rows, days, ""); d.Unsure != 0 || len(d.Work.Lines) != 2 || strings.Contains(d.Work.Say, "confirmed") {
		t.Errorf("without one: %d not confirmed, %d kinds of bar, said as %q", d.Unsure, len(d.Work.Lines), d.Work.Say)
	}
	last := days[len(days)-1]
	d := buildDashboards(append(rows, dayNumber{last, "", "install_unconfirmed", 2}), days, "")
	if d.Unsure != 2 || d.Installed != 36 || d.Failed != 3 {
		t.Errorf("%d not confirmed, %d installed, %d failed; want 2 beside the 36 and the 3", d.Unsure, d.Installed, d.Failed)
	}
	if len(d.Work.Lines) != 3 || d.Work.Lines[2].Label != "not confirmed as installed" || d.Work.Lines[2].Class != "second" || d.Work.Lines[2].Last != "2 in all" ||
		!strings.Contains(d.Work.Say, "not confirmed as installed") {
		t.Errorf("the chart of the work: %+v, said as %q", d.Work.Lines, d.Work.Say)
	}
	bars := 0
	for _, b := range d.Work.Bars {
		if b.Class == "second" {
			bars++
			if !strings.HasSuffix(b.Say, ": 2 not confirmed as installed") {
				t.Errorf("the bar says %q", b.Say)
			}
		}
	}
	if bars != 1 {
		t.Errorf("%d bars of updates not confirmed as installed, want the one day's", bars)
	}

	// The made-up past has three, each on a day of its own, between a
	// month and a quarter back: a month's page is that of a fleet that has
	// none, and a quarter's and a year's show the three, few beside what
	// was installed, whatever the size of the fleet.
	today := time.Date(2026, 10, 8, 15, 0, 0, 0, time.Local)
	for _, size := range []int{6, 48} {
		past := madePast(today, 120, size)
		for length, want := range map[int]int64{30: 0, 90: 3, 365: 3} {
			made := buildDashboards(past, dashDays(today, length), "")
			seen := 0
			for _, b := range made.Work.Bars {
				if b.Class == "second" {
					seen++
				}
			}
			if made.Unsure != want || seen != int(want) || made.Installed < 10*want || (want == 0) != (len(made.Work.Lines) == 2) {
				t.Errorf("a fleet of %d over %d days: %d not confirmed on %d days beside %d installed, want %d", size, length, made.Unsure, seen, made.Installed, want)
			}
		}
	}

	// The page: nothing of it until there is one, then a count, a line of
	// the chart's key and a sentence that says what it is.
	defer logs.Reset()
	s := newSite(t)
	v := s.account("the-viewer", "viewer")
	if _, page := v.get("/dashboard"); strings.Contains(page, "confirmed as installed") {
		t.Error("a portal that never had one speaks of updates not confirmed as installed")
	}
	yesterday := numberDay(time.Now().AddDate(0, 0, -1))
	if err := s.p.store.noteNumbers(numberOp{numberSet, []dayNumber{{yesterday, "", "devices", 2}, {yesterday, "", "install_unconfirmed", 1}, {yesterday, "", "installed", 4}}}); err != nil {
		t.Fatal(err)
	}
	_, page := v.get("/dashboard")
	for _, want := range []string{`<span class="tile warn wide" id="unconfirmed"><strong>1</strong><span>not confirmed as installed: the install reported a failure, or the scan after it did not finish, and the update is no longer listed, so nothing says whether it is on the machine. Look on the machine; a check will list the update again if it is still needed. <a href="/jobs">Jobs</a> has each one, marked unconfirmed.</span></span>`, `<span class="series second">not confirmed as installed <strong>1 in all</strong></span>`,
		`<rect class="bar second"`, `in the updates that left a list.</p>`, `<strong>4</strong><span>updates installed</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// The counts stand by what they count: the runs and the restarts they
	// began, then the updates installed and failed, and under those two
	// the updates not confirmed as installed, which add to them. Two to a
	// row, that leaves no count beside a hole, with or without the last.
	at := -1
	for _, id := range []string{`id="work-runs"`, `id="work-restarts"`, `id="work-installed"`, `id="work-failed"`, `id="unconfirmed"`} {
		next := strings.Index(page, id)
		if next < 0 || next < at {
			t.Errorf("%s is missing or out of its place among the counts of the work", id)
		}
		at = next
	}
}
