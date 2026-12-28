// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The Dashboard page: how the fleet stands now (overview.go counts
// that), and how it has stood and what was done, day by day, drawn from the
// numbers of each day (numbers.go). The page is made here whole:
// every chart is a drawing the server writes out, so it needs no script and
// shows the same in a browser, in print and in a picture of the page.

// dashRanges are the lengths of time, in days, the page can show.
var dashRanges = []int{30, 90, 365}

// The drawing every chart is made on, and the part of it the values are
// drawn in.
const (
	dashW, dashH                           = 720, 220
	dashLeft, dashRight, dashTop, dashFoot = 46.0, 708.0, 12.0, 188.0
)

// dashMark is a place on a chart with words: a line of the scale, a day
// under it, or a lone point.
type dashMark struct{ X, Y, Label, Anchor string }

// dashLine is one line of a chart: the stretches of days it has a value
// for, each as the points of a line, and the days that stand alone. Last is
// its latest value, in words.
type dashLine struct {
	Label, Class, Last string
	Segments           []string
	Dots               []dashMark
}

// dashBar is one bar of a chart.
type dashBar struct{ X, Y, W, H, Class, Say string }

// dashChart is a chart ready to be written out. Say is what it shows, for
// whoever cannot see it. Empty is so when no day of it holds a value.
type dashChart struct {
	Say   string
	Scale []dashMark
	Days  []dashMark
	Lines []dashLine
	Bars  []dashBar
	Empty bool
}

// dashSeries is the values one line or one layer of bars is drawn from: a
// value for each day, and whether the day has one.
type dashSeries struct {
	Label, Class string
	Values       []float64
	Has          []bool
}

// dashDays are the days the page shows, oldest first, ending today.
func dashDays(now time.Time, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = numberDay(now.AddDate(0, 0, i-n+1))
	}
	return out
}

// niceTop is the top of a scale that holds v: 1, 2 or 5 times a power of
// ten, and never less than 1.
func niceTop(v float64) float64 {
	if v <= 1 {
		return 1
	}
	power := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 5, 10} {
		if v <= m*power {
			return m * power
		}
	}
	return 10 * power
}

func dashNum(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

// dashValue is a value in words: a whole number, with its unit.
func dashValue(v float64, unit string) string {
	return strconv.FormatInt(int64(math.Round(v)), 10) + unit
}

// dashShort is a day as a chart names it: 8 Oct.
func dashShort(day string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return t.Format("2 Jan")
}

// dashFrame is the scale and the days of a chart whose scale ends at top.
func dashFrame(days []string, top float64, unit string) (scale, under []dashMark) {
	for _, part := range []float64{0, 0.5, 1} {
		y := dashFoot - (dashFoot-dashTop)*part
		scale = append(scale, dashMark{Y: dashNum(y), X: dashNum(y + 4), Label: dashValue(top*part, unit)})
	}
	if len(days) == 0 {
		return scale, nil
	}
	under = []dashMark{{X: dashNum(dashLeft), Label: dashShort(days[0]), Anchor: "start"}}
	if len(days) > 2 {
		under = append(under, dashMark{X: dashNum((dashLeft + dashRight) / 2), Label: dashShort(days[len(days)/2]), Anchor: "middle"})
	}
	if len(days) > 1 {
		under = append(under, dashMark{X: dashNum(dashRight), Label: dashShort(days[len(days)-1]), Anchor: "end"})
	}
	return scale, under
}

// lineChart draws lines over the days. The scale ends at top, or, when top
// is nothing, at a round number that holds every value. A day without a
// value breaks its line: nothing is drawn across what was not counted.
func lineChart(say string, days []string, top float64, unit string, series ...dashSeries) dashChart {
	c := dashChart{Say: say, Empty: true}
	if top == 0 {
		for _, s := range series {
			for i, v := range s.Values {
				if s.Has[i] && v > top {
					top = v
				}
			}
		}
		top = niceTop(top)
	}
	c.Scale, c.Days = dashFrame(days, top, unit)
	x := func(i int) float64 {
		if len(days) < 2 {
			return (dashLeft + dashRight) / 2
		}
		return dashLeft + (dashRight-dashLeft)*float64(i)/float64(len(days)-1)
	}
	y := func(v float64) float64 { return dashFoot - (dashFoot-dashTop)*math.Min(v, top)/top }
	for _, s := range series {
		line := dashLine{Label: s.Label, Class: s.Class}
		var run []string
		end := func() {
			switch {
			case len(run) == 1:
				at := strings.SplitN(run[0], ",", 2)
				line.Dots = append(line.Dots, dashMark{X: at[0], Y: at[1]})
			case len(run) > 1:
				line.Segments = append(line.Segments, strings.Join(run, " "))
			}
			run = nil
		}
		for i := range days {
			if !s.Has[i] {
				end()
				continue
			}
			c.Empty = false
			run = append(run, dashNum(x(i))+","+dashNum(y(s.Values[i])))
			line.Last = dashValue(s.Values[i], unit)
		}
		end()
		c.Lines = append(c.Lines, line)
	}
	return c
}

// barChart draws a bar for each day, the layers of it one upon another in
// the order given.
func barChart(say string, days []string, unit string, layers ...dashSeries) dashChart {
	c := dashChart{Say: say, Empty: true}
	top := 0.0
	for i := range days {
		sum := 0.0
		for _, s := range layers {
			if s.Has[i] {
				sum += s.Values[i]
			}
		}
		top = math.Max(top, sum)
	}
	top = niceTop(top)
	c.Scale, c.Days = dashFrame(days, top, unit)
	slot := (dashRight - dashLeft) / float64(max(len(days), 1))
	for _, s := range layers {
		c.Lines = append(c.Lines, dashLine{Label: s.Label, Class: s.Class})
	}
	for i, day := range days {
		from := dashFoot
		for n, s := range layers {
			if !s.Has[i] || s.Values[i] <= 0 {
				continue
			}
			c.Empty = false
			h := (dashFoot - dashTop) * s.Values[i] / top
			from -= h
			c.Bars = append(c.Bars, dashBar{X: dashNum(dashLeft + slot*float64(i) + slot*0.1), Y: dashNum(from), W: dashNum(math.Max(slot*0.8, 0.6)), H: dashNum(h), Class: s.Class,
				Say: dashShort(day) + ": " + dashValue(s.Values[i], unit) + " " + s.Label})
			total, _ := strconv.ParseFloat(strings.TrimSuffix(c.Lines[n].Last, unit), 64)
			c.Lines[n].Last = dashValue(total+s.Values[i], unit)
		}
	}
	for n := range c.Lines {
		if c.Lines[n].Last == "" {
			c.Lines[n].Last = dashValue(0, unit)
		}
		c.Lines[n].Last += " in all"
	}
	return c
}

// dashWait is how long the updates of one class waited before they left a
// device's list: how many, in each length of wait, with the mean and the
// longest in days.
type dashWait struct {
	Label, Class  string
	Count         int64
	Buckets       []int64
	Mean          string
	Longest       int64
	Soon, SoonPct int64 // within a week
}

// ratingWords are the classes as the page names them.
var ratingWords = map[string]string{"critical": "Critical security fixes", "important": "Important security fixes", "moderate": "Moderate security fixes",
	"low": "Low security fixes", "unrated": "Security fixes without a rating", "other": "Updates that are no security fix"}

// dashTag is one tag of the group the page counts by: its devices now, and
// what part of them was up to date at the start of the time shown and is
// now, with the line between.
type dashTag struct {
	Name                    string
	Devices                 int64
	Was, Now, Secure, Spark string
	Change                  string
	Better, Worse           bool
	// Gone says the tag had no device on the last day shown, so there is
	// no "now" to say of it, and Last is the last day it had one.
	Gone bool
	Last string
}

// dashRun is how many runs ended one way.
type dashRun struct {
	State string
	Count int64
}

// dashboards is everything the page shows.
type dashboards struct {
	Days  int
	First string // the first day shown that holds a number
	// Late says the numbers begin after the first day shown, and Missing
	// is how many days after they begin were not counted.
	Late bool
	// RuleFrom is the first day shown whose numbers count only the
	// devices that were reporting, when earlier days shown do not.
	RuleFrom string
	Missing  int
	Any      bool

	Patched, Fleet, Exposure, Pending, Work dashChart

	Waits     []dashWait
	WaitHeads []string
	Left      int64

	Runs                                []dashRun
	RunsAll, Installed, Failed, Restart int64
	// Unsure is the updates not confirmed as installed.
	Unsure int64

	By     string
	Groups []string
	Tags   []dashTag
}

// dashMostTags is how many tags of a group the page shows.
const dashMostTags = 50

// buildDashboards makes the page from the numbers of the days it shows.
func buildDashboards(rows []dayNumber, days []string, by string) dashboards {
	d := dashboards{Days: len(days), By: by}
	at := map[string]int{}
	for i, day := range days {
		at[day] = i
	}
	n := len(days)
	fleet := map[string][]float64{}
	has := map[string][]bool{}
	sums := map[string]int64{}
	most := map[string]int64{}
	type tagDays struct {
		devices, current, secure []float64
		has                      []bool
	}
	tags := map[string]*tagDays{}
	groups := map[string]bool{}
	for _, r := range rows {
		i, ok := at[r.Day]
		if !ok {
			continue
		}
		if name, isTag := strings.CutPrefix(r.Scope, "tag:"); isTag {
			group := tagGroup(name)
			groups[group] = true
			if group != by {
				continue
			}
			t := tags[name]
			if t == nil {
				t = &tagDays{make([]float64, n), make([]float64, n), make([]float64, n), make([]bool, n)}
				tags[name] = t
			}
			switch r.Name {
			case "devices":
				t.devices[i], t.has[i] = float64(r.Value), true
			case "current":
				t.current[i] = float64(r.Value)
			case "secure":
				t.secure[i] = float64(r.Value)
			}
			continue
		}
		if r.Scope != "" {
			continue
		}
		if fleet[r.Name] == nil {
			fleet[r.Name], has[r.Name] = make([]float64, n), make([]bool, n)
		}
		fleet[r.Name][i], has[r.Name][i] = float64(r.Value), true
		if strings.HasPrefix(r.Name, "left_longest:") {
			most[r.Name] = max(most[r.Name], r.Value)
		} else {
			sums[r.Name] += r.Value
		}
		if d.First == "" || r.Day < d.First {
			d.First = r.Day
		}
	}
	d.Any = d.First != ""
	for g := range groups {
		d.Groups = append(d.Groups, g)
	}
	sort.Strings(d.Groups)

	// A number of how things stood is there on every day that was counted
	// at all, so the days "devices" has say which days those are.
	counted := has["devices"]
	if counted == nil {
		counted = make([]bool, n)
	}
	// The page says where its numbers begin, and that days are missing,
	// only when that is so of the days shown.
	if d.Any {
		d.Late = d.First != days[0]
		for i, day := range days {
			if day > d.First && !counted[i] {
				d.Missing++
			}
		}
	}
	get := func(name string) []float64 {
		if v := fleet[name]; v != nil {
			return v
		}
		return make([]float64, n)
	}
	gauge := func(label, class, name string) dashSeries {
		return dashSeries{label, class, get(name), counted}
	}
	// A share of the devices that report, on the days any did.
	share := func(label, class, name string) dashSeries {
		s := dashSeries{label, class, make([]float64, n), make([]bool, n)}
		of := get("reporting")
		for i, v := range get(name) {
			if counted[i] && of[i] > 0 {
				s.Values[i], s.Has[i] = 100*v/of[i], true
			}
		}
		return s
	}
	// What happened on a day is nothing on a day nothing happened, as long
	// as the day was counted.
	happened := func(label, class, name string) dashSeries {
		return dashSeries{label, class, get(name), counted}
	}
	d.Patched = lineChart("The part of the devices that report which is up to date, and the part with no security fix pending, each day", days, 100, "%",
		share("up to date", "ok", "current"), share("no security fix pending", "second", "secure"))
	// "Reporting" is the devices that were reporting. A day kept before
	// the numbers counted that way (gaugeReportingOnly) holds the ones
	// that had stopped among them, and holds how many those were, so the
	// line is drawn of the same thing on every day. No other number of
	// such a day can be put right the same way; RuleFrom is the day they
	// are counted the new way from, when days of both kinds are shown.
	only, reporting := get(gaugeReportingOnly), append([]float64(nil), get("reporting")...)
	older := false
	for i := range days {
		switch {
		case !counted[i]:
		case only[i] == 0:
			reporting[i] = math.Max(0, reporting[i]-get("silent")[i])
			older = true
		case older && d.RuleFrom == "":
			d.RuleFrom = dashShort(days[i])
		}
	}
	d.Fleet = lineChart("Devices, how many of them were reporting, and how many had stopped reporting, each day", days, 0, "",
		gauge("devices", "plain", "devices"), dashSeries{"reporting", "ok", reporting, counted}, gauge("stopped reporting", "danger", "silent"))
	severe := dashSeries{"rated critical or important", "danger", make([]float64, n), counted}
	for i := range severe.Values {
		severe.Values[i] = get("vulns:critical")[i] + get("vulns:important")[i]
	}
	d.Exposure = lineChart("Published vulnerabilities with a fix waiting somewhere, and those of them rated critical or important, each day", days, 0, "",
		gauge("vulnerabilities with a fix waiting", "second", "vulns"), severe, gauge("devices with one", "plain", "vuln_devices"))
	d.Pending = lineChart("Updates pending, security fixes among them, and devices that wait for a restart, each day", days, 0, "",
		gauge("updates pending", "plain", "updates"), gauge("security fixes pending", "danger", "security_updates"), gauge("devices waiting for a restart", "second", "restart"))
	// An update that an install which reported a failure was asked for,
	// and that a scan no longer lists, is neither: nothing says whether
	// it is on the machine. It is drawn and counted apart, and only when
	// there was one in the days shown.
	work := []dashSeries{happened("installed", "ok", "installed"), happened("failed to install", "danger", "install_failed")}
	say := "Updates installed and updates that failed to install, each day"
	if sums["install_unconfirmed"] > 0 {
		work = append(work, happened("not confirmed as installed", "second", "install_unconfirmed"))
		say = "Updates installed, updates that failed to install, and updates not confirmed as installed, each day"
	}
	d.Work = barChart(say, days, "", work...)

	d.WaitHeads = []string{"1 day"}
	for _, b := range waitBuckets[1:] {
		d.WaitHeads = append(d.WaitHeads, strconv.Itoa(b)+" days")
	}
	d.WaitHeads = append(d.WaitHeads, "longer")
	for _, rating := range ratings {
		w := dashWait{Label: ratingWords[rating], Class: rating, Longest: most["left_longest:"+rating]}
		for _, b := range append(append([]int{}, waitBuckets...), 0) {
			v := sums["left:"+rating+":"+strconv.Itoa(b)]
			w.Buckets = append(w.Buckets, v)
			w.Count += v
			if b != 0 && b <= 7 {
				w.Soon += v
			}
		}
		if w.Count == 0 {
			continue
		}
		w.Mean = strconv.FormatFloat(float64(sums["left_days:"+rating])/float64(w.Count), 'f', 1, 64)
		w.SoonPct = int64(math.Round(100 * float64(w.Soon) / float64(w.Count)))
		d.Left += w.Count
		d.Waits = append(d.Waits, w)
	}

	for name, v := range sums {
		if state, ok := strings.CutPrefix(name, "runs:"); ok && v > 0 {
			d.Runs = append(d.Runs, dashRun{state, v})
			d.RunsAll += v
		}
	}
	sort.Slice(d.Runs, func(a, b int) bool {
		return d.Runs[a].Count > d.Runs[b].Count || d.Runs[a].Count == d.Runs[b].Count && d.Runs[a].State < d.Runs[b].State
	})
	d.Installed, d.Failed, d.Restart, d.Unsure = sums["installed"], sums["install_failed"], sums["restarts"], sums["install_unconfirmed"]

	for name, t := range tags {
		first, last := -1, -1
		for i := range days {
			if t.has[i] && t.devices[i] > 0 {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		if last < 0 {
			continue
		}
		part := func(of []float64, i int) float64 { return 100 * of[i] / t.devices[i] }
		line := dashSeries{Values: make([]float64, n), Has: make([]bool, n)}
		for i := range days {
			if t.has[i] && t.devices[i] > 0 {
				line.Values[i], line.Has[i] = part(t.current, i), true
			}
		}
		row := dashTag{Name: name, Devices: int64(t.devices[last]), Was: dashValue(part(t.current, first), "%"), Now: dashValue(part(t.current, last), "%"),
			Secure: dashValue(part(t.secure, last), "%"), Spark: sparkOf(line)}
		change := math.Round(part(t.current, last)) - math.Round(part(t.current, first))
		row.Better, row.Worse = change > 0, change < 0
		row.Gone, row.Last = last != n-1, dashShort(days[last])
		row.Change = fmt.Sprintf("%+d", int(change))
		if change == 0 {
			row.Change = "0"
		}
		d.Tags = append(d.Tags, row)
	}
	sort.Slice(d.Tags, func(a, b int) bool {
		return d.Tags[a].Devices > d.Tags[b].Devices || d.Tags[a].Devices == d.Tags[b].Devices && d.Tags[a].Name < d.Tags[b].Name
	})
	return d
}

// The small drawing a tag's row has.
const sparkW, sparkH = 120.0, 24.0

// sparkOf is the points of a small line of a share over the days, from
// nothing at its foot to all at its top. Days without a value are passed
// over: the line is for the shape, and the figures beside it are exact.
func sparkOf(s dashSeries) string {
	var pts []string
	for i, v := range s.Values {
		if !s.Has[i] {
			continue
		}
		x := sparkW / 2
		if len(s.Values) > 1 {
			x = 1 + (sparkW-2)*float64(i)/float64(len(s.Values)-1)
		}
		pts = append(pts, dashNum(x)+","+dashNum(sparkH-1-(sparkH-2)*v/100))
	}
	if len(pts) == 1 {
		// One day is drawn as a short level stroke, so that it shows.
		at := strings.SplitN(pts[0], ",", 2)
		x, _ := strconv.ParseFloat(at[0], 64)
		return dashNum(x-2) + "," + at[1] + " " + dashNum(x+2) + "," + at[1]
	}
	return strings.Join(pts, " ")
}

// dashRange is the length of time a request asks for: one of the lengths
// there are, and the shortest for anything else.
func dashRange(r *http.Request) int {
	asked, _ := strconv.Atoi(r.URL.Query().Get("days"))
	for _, n := range dashRanges {
		if n == asked {
			return n
		}
	}
	return dashRanges[0]
}

// dashNumbers reads the numbers of the days shown, with how things stand
// at this moment in place of what was last written for today: the page's
// last day then agrees with every other page, and a portal's first day is
// there from its first device. What happened today is as it was kept. A
// portal no device has joined has nothing to say of today.
func (p *Portal) dashNumbers(days []string, now time.Time) ([]dayNumber, error) {
	return p.dashNumbersOf(days, now, p.Devices())
}

// dashNumbersOf is dashNumbers for a caller that already holds its copy of
// the devices, so that a fleet of thousands is copied once and not once
// for each part.
func (p *Portal) dashNumbersOf(days []string, now time.Time, devices []Device) ([]dayNumber, error) {
	rows, err := p.store.numbers(days[0], days[len(days)-1], true)
	if err != nil {
		return nil, err
	}
	return dashToday(rows, days, now, devices, p.vulnTotals(), true), nil
}

// dashLimit is how long the Dashboard page waits for the database, for
// everything it asks of it together. It is well under the time the server
// gives a page to be written (portal.go), so a database that is slow or
// away ends as a page that says what is missing and never as a connection
// closed with nothing said. The page is the one a person lands on, and how
// the fleet stands is held in memory: it is shown whatever the database
// does. It is also under the twenty seconds the tests give a page
// (tests/storage.sh), so that a database that hangs is seen there as this
// page and not as no answer.
var dashLimit = 15 * time.Second

// errDashSlow is what a reading ends with when the database has not
// answered within dashLimit.
var errDashSlow = errors.New("the database did not answer in the time the page waits for it")

// dashReply is what the database answered to one thing asked of it.
type dashReply[T any] struct {
	got T
	err error
}

// dashAskFor asks the database one thing beside whatever else is asked, and
// gives where the answer will be. The asking ends by the store's own
// limit when nobody waits for it any longer.
func dashAskFor[T any](read func() (T, error)) <-chan dashReply[T] {
	c := make(chan dashReply[T], 1)
	go func() {
		got, err := read()
		c <- dashReply[T]{got, err}
	}()
	return c
}

// dashReplyOf is the answer, or errDashSlow when ctx ends first.
func dashReplyOf[T any](ctx context.Context, c <-chan dashReply[T]) (T, error) {
	select {
	case a := <-c:
		return a.got, a.err
	case <-ctx.Done():
		// An answer that is there is taken, though the time is up: one
		// thing asked may have used all of it while another answered at
		// once.
		select {
		case a := <-c:
			return a.got, a.err
		default:
		}
		var none T
		return none, errDashSlow
	}
}

// dashRead is everything the Dashboard page asks of the database, asked
// together and waited for no longer than dashLimit: the numbers kept of
// the days shown, with today as it stands, and the count of published
// vulnerabilities with a fix waiting. Either may be missing. err says the
// numbers of the days could not be read, and then there are none; counted
// says whether the vulnerabilities were, and when they were not the
// numbers kept of them for today are left as they were last written.
// Then totals is the count as it was last read and asOf when that was,
// which is nought when it was never read.
func (p *Portal) dashRead(days []string, now time.Time, devices []Device) (rows []dayNumber, totals vulnTotals, counted bool, asOf time.Time, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), dashLimit)
	defer cancel()
	kept := dashAskFor(func() ([]dayNumber, error) { return p.store.numbers(days[0], days[len(days)-1], true) })
	count := dashAskFor(func() (vulnTotals, error) { return p.vulnTotals(), nil })
	totals, slow := dashReplyOf(ctx, count)
	// The count is this view's own when it came in time and the reading
	// behind it did not fail. Otherwise it is what was read last, said
	// with when that was, or nothing when it was never read.
	last, at, failed := p.vulnTotalsLast()
	if counted = slow == nil && !failed; !counted {
		totals, asOf = last, at
		why := "the reading failed"
		if slow != nil {
			why = slow.Error()
		}
		logs.Logf("error", "The count of published vulnerabilities with a fix waiting could not be read for the Dashboard, which shows what was read last", "why", why)
	}
	rows, err = dashReplyOf(ctx, kept)
	if err != nil {
		return nil, totals, counted, asOf, err
	}
	return dashToday(rows, days, now, devices, totals, counted), totals, counted, asOf, nil
}

// dashToday is the numbers read of the days shown with how things stand at
// this moment in place of what was last written for today. When the
// vulnerabilities could not be counted now, what was last written of them
// for today stays.
func dashToday(rows []dayNumber, days []string, now time.Time, devices []Device, totals vulnTotals, counted bool) []dayNumber {
	ofVulns := func(name string) bool { return strings.HasPrefix(name, "vuln") }
	live := gauges(devices, totals, now)
	joined := false
	for _, r := range live {
		joined = joined || r.Scope == "" && r.Name == "devices" && r.Value > 0
	}
	today := numberDay(now)
	if !joined || today != days[len(days)-1] {
		return rows
	}
	kept := make([]dayNumber, 0, len(rows)+len(live))
	for _, r := range rows {
		if r.Day != today || r.Scope == "" && (!isGauge(r.Name) || !counted && ofVulns(r.Name)) {
			kept = append(kept, r)
		}
	}
	for _, r := range live {
		if counted || r.Scope != "" || !ofVulns(r.Name) {
			kept = append(kept, r)
		}
	}
	sort.SliceStable(kept, func(a, b int) bool {
		x, y := kept[a], kept[b]
		if x.Day != y.Day {
			return x.Day < y.Day
		}
		if x.Scope != y.Scope {
			return x.Scope < y.Scope
		}
		return x.Name < y.Name
	})
	return kept
}

// dashTagRow is one tag of the group the page counts by: how it stands
// now, and how it has gone over the days shown when the portal kept its
// numbers.
type dashTagRow struct {
	overviewCount
	Past *dashTag
}

// dashTagRows is the tags of a group as the page lists them, each once:
// the tags a reporting device carries now, the one with the most pending
// first, and then the tags that had a device in the days shown and have
// none that reports now.
func dashTagRows(now []overviewCount, past []dashTag) []dashTagRow {
	kept := map[string]*dashTag{}
	for i := range past {
		kept[past[i].Name] = &past[i]
	}
	out := make([]dashTagRow, 0, len(now)+len(past))
	for _, c := range now {
		out = append(out, dashTagRow{c, kept[c.Name]})
		delete(kept, c.Name)
	}
	for i := range past {
		if kept[past[i].Name] != nil {
			out = append(out, dashTagRow{overviewCount{Name: past[i].Name}, &past[i]})
		}
	}
	// A tag no reporting device carries now has no figure of now, whatever
	// was last kept of it.
	for i := range out {
		if out[i].Devices == 0 && out[i].Past != nil && !out[i].Past.Gone {
			gone := *out[i].Past
			gone.Gone = true
			out[i].Past = &gone
		}
	}
	return out
}

// dashRangeKept says whether a length of time is one a saved view keeps:
// one of the lengths there are that is not the one the page shows anyway.
func dashRangeKept(asked string) bool {
	n, _ := strconv.Atoi(asked)
	for _, each := range dashRanges[1:] {
		if each == n {
			return true
		}
	}
	return false
}

// webDashboard serves the Dashboard page and its spreadsheet, and sends on
// whoever asks at the addresses of the two pages it was made from.
func (p *Portal) webDashboard(mux *http.ServeMux) {
	mux.HandleFunc("GET /dashboard", p.signedIn(areaOverview, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		now := time.Now()
		n, by := dashRange(r), text.Clip(r.URL.Query().Get("by"), 40)
		jobs, tasks, _, _, _ := p.snapshot()
		devices := p.Devices()
		days := dashDays(now, n)
		// How the fleet stands is held in memory and is shown whatever
		// the database does. What the database is asked for may be
		// missing, and then the page says so where it would have been.
		rows, totals, counted, asOf, err := p.dashRead(days, now, devices)
		countedAgo := ""
		if !counted && !asOf.IsZero() {
			countedAgo = text.Ago(now.Sub(asOf))
		}
		if err != nil {
			logs.Logf("error", "The numbers of each day could not be read; the Dashboard is shown without them", "why", err.Error())
		}
		// The page counts by the tags of one group: the one asked for, or
		// the first there is. A group is one a reporting device carries a
		// tag of now, or one a day shown kept a number for.
		live, byGroup := overviewGroups(devices, now)
		past := buildDashboards(rows, days, by)
		groups := append([]string(nil), live...)
		for _, g := range past.Groups {
			if !model.Has(groups, g) {
				groups = append(groups, g)
			}
		}
		sort.Strings(groups)
		if by == "" && len(groups) > 0 {
			by = groups[0]
			past = buildDashboards(rows, days, by)
		}
		tags := dashTagRows(byGroup[by], past.Tags)
		found := len(tags)
		if found > dashMostTags {
			tags = tags[:dashMostTags]
		}
		// Either choice keeps the other, and leaves the reader at the part
		// of the page it changes. The groups are chosen between while they
		// are few; beyond that one is asked for by name.
		var ranges, chosen []chip
		for _, each := range dashRanges {
			ranges = append(ranges, chip{strconv.Itoa(each) + " days", sheetLink("/dashboard", "days", strconv.Itoa(each), "by", by) + "#over-time", 0, each == n})
		}
		if len(groups) <= pickAll {
			for _, g := range groups {
				chosen = append(chosen, chip{g, sheetLink("/dashboard", "days", strconv.Itoa(n), "by", g) + "#by-tag", 0, g == by})
			}
		}
		_, life := supportOf(devices, now)
		now0 := buildOverviewWith(devices, tasks, totals.Vulns, now, p.Cfg().StuckDays)
		now0.Policies = policiesInTrouble(jobs)
		uncovered, _ := p.gaps(now)
		now0.Uncovered = uncovered.Devices
		if times, err := p.patchingTimes(devices, fixSpanUsual, now); err != nil {
			logs.Logf("error", "The fixes past their deadline could not be counted", "why", err.Error())
		} else {
			now0.Late, _ = times.late()
		}
		p.mu.Lock()
		now0.HoldsDue = p.holdsDue(now)
		p.done()
		render(w, "dashboard.html", struct {
			view
			// Now is how the fleet stands, Past how it has gone over Days
			// days, the first of which that holds a number is FirstOn.
			Now     overview
			Past    dashboards
			Days    int
			FirstOn string
			// Unsupported is how many devices run a system whose
			// publisher's support has ended.
			Unsupported int
			// By is the group the page counts by, GroupChips the groups
			// there are when they are few enough to list and GroupsFound
			// how many there are; Tags is the tags of By, TagsFound how
			// many it has and TagsMost how many the page shows.
			By                  string
			Ranges, GroupChips  []chip
			GroupsFound         int
			Tags                []dashTagRow
			TagsFound, TagsMost int
			Sheet               string
			// PastAway says the numbers of the days shown could not be
			// read just now. VulnsAway says the vulnerabilities could not
			// be counted and never were, and VulnsAsOf, when they could not
			// be counted now, how long ago the count shown was read.
			VulnsAsOf           string
			PastAway, VulnsAway bool
		}{p.view(r, "Dashboard", "dashboard", s), now0, past, n, dashShort(past.First), life[support.Ended],
			by, ranges, chosen, len(groups), tags, found, dashMostTags, sheetLink("/dashboard.csv", "days", strconv.Itoa(n)), countedAgo, err != nil, !counted && asOf.IsZero()})
	}))
	mux.HandleFunc("GET /dashboard.csv", p.signedIn(areaOverview, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		n := dashRange(r)
		days := dashDays(time.Now(), n)
		rows, _, _, _, err := p.dashRead(days, time.Now(), p.Devices())
		if err != nil {
			logs.Logf("error", "The numbers of each day could not be read for a spreadsheet", "why", err.Error())
			http.Error(w, "The numbers of each day could not be read just now, because the database does not answer. Nothing was changed; try again in a moment.", http.StatusServiceUnavailable)
			return
		}
		out := sheet(w, "numbers-of-each-day", "day", "of", "number", "value")
		for _, row := range rows {
			of := "every device"
			if name, isTag := strings.CutPrefix(row.Scope, "tag:"); isTag {
				of = "tag " + name
			}
			out.Write([]string{row.Day, plain(of), plain(row.Name), strconv.FormatInt(row.Value, 10)})
		}
		out.Flush()
	}))
	// The page was two, Overview and Dashboards. Their addresses are in
	// bookmarks, saved views and other programs, so each still answers,
	// with where the page is now and whatever it was asked. Only a reader
	// who may see the page is told so.
	moved := func(to string) func(http.ResponseWriter, *http.Request, *session) {
		return func(w http.ResponseWriter, r *http.Request, s *session) {
			at := to
			if r.URL.RawQuery != "" {
				at += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, at, http.StatusPermanentRedirect)
		}
	}
	mux.HandleFunc("GET /overview", p.signedIn(areaOverview, levelRead, moved("/dashboard")))
	mux.HandleFunc("GET /dashboards", p.signedIn(areaOverview, levelRead, moved("/dashboard")))
	mux.HandleFunc("GET /dashboards.csv", p.signedIn(areaOverview, levelRead, moved("/dashboard.csv")))
}

// notes is what the page says of the days it shows beyond what the charts
// draw: above the charts one sentence at most, and under the first chart
// whatever else is so. Three things can be so at once: the numbers begin
// after the first day shown, days after that were not counted, and the
// older days counted a device that had stopped reporting by its last
// report. The last changes what every figure means, so it is the one said
// above when it is so, and the other two go under the chart, where the
// lines that begin late and stop are. Without it the other two are said
// above, as one sentence.
func (d dashboards) notes() (above, under string) {
	begin := ""
	switch missing := text.Plural(d.Missing, "day"); {
	case d.Late && d.Missing > 0:
		begin = "The numbers begin on " + dashShort(d.First) + ", and " + missing + " since " + map[bool]string{true: "was", false: "were"}[d.Missing == 1] + " not counted: a line stops there."
	case d.Late:
		begin = "The numbers begin on " + dashShort(d.First) + "."
	case d.Missing > 0:
		begin = strconv.Itoa(d.Missing) + " of these days " + map[bool]string{true: "was", false: "were"}[d.Missing == 1] + " not counted: a line stops there."
	}
	if d.RuleFrom == "" {
		return begin, ""
	}
	return "Before " + d.RuleFrom + " a device that had stopped reporting was still counted by its last report, in every figure but the chart of the fleet.", begin
}

// Above is the one sentence the page says above the charts, when there is
// one, and Under what else is so, said under the first chart.
func (d dashboards) Above() string { above, _ := d.notes(); return above }

// Under is the second of notes.
func (d dashboards) Under() string { _, under := d.notes(); return under }
