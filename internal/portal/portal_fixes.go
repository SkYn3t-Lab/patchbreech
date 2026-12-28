// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The Patching times page: how much was fixed by its deadline and how long it
// took, by the importance of the device and the urgency of the fix, with its
// spreadsheet and what the API gives of it (fixes.go has the counting).

// fixSpans are the lengths of time the page offers, in days.
var fixSpans = []int{30, 90, 365}

const fixSpanUsual = 90

// fixTimes is the whole table for some devices.
type fixTimes struct {
	Days int `json:"days"`
	// Cells has every cell something was counted in, most urgent first and
	// in each urgency the least important devices first.
	Cells []fixCell `json:"cells"`
}

// patchingTimes counts the fixes of the devices given, those installed in
// the last days and those that wait.
func (p *Portal) patchingTimes(devices []Device, days int, now time.Time) (fixTimes, error) {
	out := fixTimes{Days: days, Cells: []fixCell{}}
	p.mu.Lock()
	care := make([]careFor, 0, len(devices))
	for _, d := range devices {
		if !d.Revoked {
			care = append(care, p.careOf(d.ID, d.Tags))
		}
	}
	p.done()
	known := make([]string, 0, len(p.known()))
	for id, on := range p.known() {
		if on {
			known = append(known, id)
		}
	}
	slices.Sort(known)
	cells, err := p.store.fixTable(care, known, now.Add(-time.Duration(days)*24*time.Hour), now)
	if err != nil {
		return out, err
	}
	slices.SortFunc(cells, func(a, b fixCell) int {
		if n := slices.Index(urgencies, a.Urgency) - slices.Index(urgencies, b.Urgency); n != 0 {
			return n
		}
		return slices.Index(importances, a.Importance) - slices.Index(importances, b.Importance)
	})
	out.Cells = append(out.Cells, cells...)
	return out, nil
}

// cell is what was counted of one urgency at one importance.
func (t fixTimes) cell(urgency, importance string) fixCell {
	for _, c := range t.Cells {
		if c.Urgency == urgency && c.Importance == importance {
			return c
		}
	}
	return fixCell{Urgency: urgency, Importance: importance}
}

// late is how many fixes are past their deadline, and how many of them held.
func (t fixTimes) late() (late, held int) {
	for _, c := range t.Cells {
		late, held = late+c.Late, held+c.Held
	}
	return late, held
}

// apiFixCell is a cell as the API gives it.
type apiFixCell struct {
	fixCell
	// Share is how many of a hundred were fixed by their deadline; it is
	// left out where none had one that has come.
	Share *float64 `json:"by_deadline_percent,omitempty"`
}

func apiFixCells(t fixTimes) []apiFixCell {
	out := make([]apiFixCell, 0, len(t.Cells))
	for _, c := range t.Cells {
		c.Mean, c.Median = tenths(c.Mean), tenths(c.Median)
		one := apiFixCell{fixCell: c}
		if share := c.Share(); share >= 0 {
			share = tenths(share)
			one.Share = &share
		}
		out = append(out, one)
	}
	return out
}

// tenths is a number with one place after the point.
func tenths(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }

// fixSpan reads how many days are asked about.
func fixSpan(asked string) (int, error) {
	if asked == "" {
		return fixSpanUsual, nil
	}
	n, err := strconv.Atoi(asked)
	if err != nil || n < 1 || n > fixKeptDays {
		return 0, fmt.Errorf("days is a whole number from 1 to %d", fixKeptDays)
	}
	return n, nil
}

// fixRow is one urgency across the table, with a cell for each importance.
type fixRow struct {
	Urgency string
	// Due is the portal's own deadline for it, in words.
	Due   string
	Cells []fixCell
}

// Importances are what a form offers for a tag.
func (view) Importances() []string { return importances }

// planDay is one deadline of a tag, as its form shows it.
type planDay struct {
	Urgency string
	Days    int
}

// PlanDays are a tag's own deadlines, one for each urgency that has one.
func (t tagRow) PlanDays() []planDay {
	var out []planDay
	for i, n := range t.Deadlines.days() {
		out = append(out, planDay{urgencies[i], *n})
	}
	return out
}

// Plan is what a tag says of its devices, in words, or nothing.
func (t tagRow) Plan() string {
	var said []string
	if t.Importance != "" {
		said = append(said, t.Importance+" importance")
	}
	for _, d := range t.PlanDays() {
		if d.Days > 0 {
			said = append(said, d.Urgency+" within "+text.Plural(d.Days, "day"))
		}
	}
	return strings.Join(said, ", ")
}

// taggedOnly keeps the devices that carry a tag, or all of them.
func taggedOnly(devices []Device, tag string) []Device {
	if tag == "" {
		return devices
	}
	return slices.DeleteFunc(slices.Clone(devices), func(d Device) bool { return !slices.Contains(d.Tags, tag) })
}

// webFixes serves the Patching times page and its spreadsheet.
func (p *Portal) webFixes(mux *http.ServeMux) {
	asked := func(r *http.Request) (string, int) {
		days, err := fixSpan(r.URL.Query().Get("days"))
		if err != nil {
			days = fixSpanUsual
		}
		return text.Clip(r.URL.Query().Get("tag"), 40), days
	}
	mux.HandleFunc("GET /patching-times", p.signedIn(areaOverview, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		tag, days := asked(r)
		times, err := p.patchingTimes(taggedOnly(p.Devices(), tag), days, time.Now())
		if err != nil {
			http.Error(w, "The times could not be read from the database: "+err.Error(), http.StatusInternalServerError)
			return
		}
		p.mu.Lock()
		set := p.cfg()
		p.done()
		own := Deadlines{set.DueExploited, set.DueCritical, set.DueHigh, set.DueMedium, set.DueLow}
		var rows []fixRow
		for i, urgency := range urgencies {
			row := fixRow{Urgency: urgency, Due: "no deadline"}
			if i < len(own.days()) && *own.days()[i] > 0 {
				row.Due = "within " + text.Plural(*own.days()[i], "day")
			}
			for _, importance := range importances {
				row.Cells = append(row.Cells, times.cell(urgency, importance))
			}
			rows = append(rows, row)
		}
		var chips []chip
		for _, n := range fixSpans {
			chips = append(chips, chip{Label: text.Plural(n, "day"), URL: sheetLink("/patching-times", "days", strconv.Itoa(n), "tag", tag), On: n == days})
		}
		_, _, _, tags, _ := p.snapshot()
		late, held := times.late()
		render(w, "fixes.html", struct {
			view
			Rows        []fixRow
			Importances []string
			Chips       []chip
			Days        int
			Tag         string
			Tags        []pick
			Late, Held  int
			// NoDeadline is whether the portal has no deadline at all.
			NoDeadline bool
			Sheet      string
		}{p.view(r, "Patching times", "fixes", s), rows, importances, chips, days, tag, tagPicks(tags), late, held, own == Deadlines{},
			sheetLink("/patching-times.csv", "days", strconv.Itoa(days), "tag", tag)})
	}))
	mux.HandleFunc("GET /patching-times.csv", p.signedIn(areaOverview, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		tag, days := asked(r)
		times, err := p.patchingTimes(taggedOnly(p.Devices(), tag), days, time.Now())
		if err != nil {
			http.Error(w, "The times could not be read from the database: "+err.Error(), http.StatusInternalServerError)
			return
		}
		out := sheet(w, "patching-times", "urgency", "importance", "fixed", "by deadline (%)", "mean days", "median days", "waiting", "late", "late and held")
		for _, c := range times.Cells {
			share := ""
			if c.Share() >= 0 {
				share = strconv.FormatFloat(tenths(c.Share()), 'f', 1, 64)
			}
			out.Write([]string{c.Urgency, c.Importance, strconv.Itoa(c.Fixed), share, strconv.FormatFloat(tenths(c.Mean), 'f', 1, 64),
				strconv.FormatFloat(tenths(c.Median), 'f', 1, 64), strconv.Itoa(c.Open), strconv.Itoa(c.Late), strconv.Itoa(c.Held)})
		}
		out.Flush()
	}))
}

// apiPatchingTimes answers GET /api/v2/patching-times for the devices a key
// is for.
func apiPatchingTimes(r *http.Request, v apiView) (any, int, error) {
	q := r.URL.Query()
	days, err := fixSpan(q.Get("days"))
	if err != nil {
		return nil, 0, err
	}
	tag := q.Get("tag")
	v.p.mu.Lock()
	missing := tag != "" && v.p.tags[tag] == nil
	v.p.done()
	if missing {
		return nil, 0, errors.New("there is no tag called " + strconv.Quote(text.Clip(tag, 40)))
	}
	times, err := v.p.patchingTimes(taggedOnly(v.devices(), tag), days, v.now)
	if err != nil {
		return nil, 0, err
	}
	return struct {
		Days  int          `json:"days"`
		Cells []apiFixCell `json:"cells"`
	}{days, apiFixCells(times)}, http.StatusOK, nil
}
