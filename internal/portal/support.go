// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The End of support page: for each device, whether the system it runs is
// still supported by whoever publishes it and until when, from the table
// of end dates in internal/support/table.go and what the device reported about its
// system. A device whose system cannot be placed exactly is "not known",
// never guessed.

// supportWarnDays is how soon an end has to be to count as ending.
const supportWarnDays = 180

// supportRow is one device as the page lists it.
type supportRow struct {
	ID, Name string
	// Reported is what the device says it runs.
	Reported string
	support.Verdict
	// EndsOn and ExtendedOn are the two dates as a person reads them.
	EndsOn, ExtendedOn, ReadOn string
}

// supportStates are the states in the order the page shows them, what
// needs a person first, each with what it is called.
var supportStates = []struct{ State, Words string }{
	{support.Ended, "support has ended"},
	{support.Ending, "ends within " + strconv.Itoa(supportWarnDays) + " days"},
	{support.Unknown, "not known"},
	{support.Supported, "supported"},
	{support.Rolling, "rolling"},
}

// supportWords is what a state is called.
func supportWords(state string) string {
	for _, s := range supportStates {
		if s.State == state {
			return s.Words
		}
	}
	return ""
}

// supportOf is every device whose access has not ended with what is known
// about the support of its system, and how many are in each state: those
// whose support ended first, the longest ago first, then those ending, the
// soonest first, then the rest, each by name among equals.
func supportOf(devices []Device, today time.Time) ([]supportRow, map[string]int) {
	var rows []supportRow
	counts := map[string]int{}
	rank := map[string]int{}
	for i, s := range supportStates {
		rank[s.State] = i
	}
	for i := range devices {
		d := &devices[i]
		if d.Revoked {
			continue
		}
		var asset *model.Asset
		if d.Report != nil {
			asset = d.Report.Asset
		}
		row := supportRow{ID: d.ID, Name: d.Name, Verdict: support.Judge(asset, today, supportWarnDays)}
		if asset != nil {
			row.Reported = strings.TrimSpace(asset.System)
			if row.Reported == "" {
				row.Reported = strings.TrimSpace(asset.SystemID + " " + asset.Version)
			}
		}
		if !row.Ends.IsZero() {
			row.EndsOn = support.Say(row.Ends, row.MonthOnly)
		}
		if !row.Extended.IsZero() {
			row.ExtendedOn = support.Say(row.Extended, false)
		}
		if !row.Read.IsZero() {
			row.ReadOn = row.Read.Format("2 January 2006")
		}
		counts[row.State]++
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(a, b int) bool {
		x, y := &rows[a], &rows[b]
		if rank[x.State] != rank[y.State] {
			return rank[x.State] < rank[y.State]
		}
		if !x.Ends.Equal(y.Ends) && !x.Ends.IsZero() && !y.Ends.IsZero() {
			return x.Ends.Before(y.Ends)
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	return rows, counts
}

// supportMatching is the rows a state and a piece of text leave. The text
// is looked for in the device's name, what it says it runs and the system
// it was placed as; it is lower case already.
func supportMatching(rows []supportRow, state, q string) []supportRow {
	if state == "" && q == "" {
		return rows
	}
	kept := make([]supportRow, 0, len(rows))
	for _, r := range rows {
		if state != "" && r.State != state {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Name+"\n"+r.Reported+"\n"+r.System), q) {
			continue
		}
		kept = append(kept, r)
	}
	return kept
}

// webSupport serves the End of support page and its spreadsheet.
func (p *Portal) webSupport(mux *http.ServeMux) {
	asked := func(r *http.Request) (string, string) {
		state := r.URL.Query().Get("state")
		if supportWords(state) == "" {
			state = ""
		}
		return state, strings.ToLower(strings.TrimSpace(text.Clip(r.URL.Query().Get("q"), 200)))
	}
	mux.HandleFunc("GET /support", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		state, q := asked(r)
		today := time.Now()
		all, counts := supportOf(p.Devices(), today)
		rows := supportMatching(all, state, q)
		type chip struct {
			Label, URL string
			Count      int
			On         bool
		}
		chips := []chip{{"every device", sheetLink("/support", "q", q), len(all), state == ""}}
		for _, st := range supportStates {
			if counts[st.State] > 0 || st.State == state {
				chips = append(chips, chip{st.Words, sheetLink("/support", "state", st.State, "q", q), counts[st.State], state == st.State})
			}
		}
		found := len(rows)
		rows, turned := turn(rows, listMost, r)
		read := ""
		if at := support.TableRead(); !at.IsZero() {
			read = at.Format("2 January 2006")
		}
		render(w, "support.html", struct {
			view
			Rows                  []supportRow
			Chips                 []chip
			State, Query          string
			Found, Total, Most    int
			Ended, Ending, Within int
			// Read is when the oldest of the publishers' pages was read,
			// and Stale that this was long enough ago to say so.
			Read  string
			Stale bool
			Sheet string
			Turn  turning
		}{p.view(r, "End of support", "support", s), rows, chips, state, q, found, len(all), listMost,
			counts[support.Ended], counts[support.Ending], supportWarnDays, read, support.TableStale(today), sheetLink("/support.csv", "state", state, "q", q), turned})
	}))
	mux.HandleFunc("GET /support.csv", p.signedIn(areaInventory, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		state, q := asked(r)
		all, _ := supportOf(p.Devices(), time.Now())
		out := sheet(w, "end-of-support", "device", "reports it runs", "placed as", "support", "ends", "days left", "longer support", "longer support ends", "source", "read")
		day := func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.Format("2006-01-02")
		}
		for _, row := range supportMatching(all, state, q) {
			days := ""
			if !row.Ends.IsZero() {
				days = strconv.Itoa(row.Days)
			}
			out.Write([]string{plain(row.Name), plain(row.Reported), plain(row.System), supportWords(row.State), day(row.Ends), days,
				plain(row.ExtendedName), day(row.Extended), plain(row.Source), day(row.Read)})
		}
		out.Flush()
	}))
}
