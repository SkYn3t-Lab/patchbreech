// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// The Not covered page: every pending update that nothing installs, with
// why (gaps.go), its spreadsheet and what the API gives of it.

// gapRow is one line of the page.
type gapRow struct {
	gapLine
	// Why is the reason in the words of the page, and Waiting since when
	// the first device has had it pending, in words.
	Why, Waiting string
}

// gapRowOf puts a line into the page's words.
func gapRowOf(l gapLine, now time.Time) gapRow {
	row := gapRow{gapLine: l}
	switch l.Reason {
	case gapNoPolicy:
		row.Why = "No policy covers the device."
	case gapPassed:
		row.Why = "No policy on the device takes it. The device's own page says why each one leaves it."
	case gapCannot:
		row.Why = "Cannot be installed automatically: " + l.Blocked
		if l.Blocked == "" {
			row.Why = "Cannot be installed automatically: it names no version to move to."
		}
	case gapUnknown:
		row.Why = "No package manager knows of it: it was put there by hand, and nothing can say whether a newer one exists."
		if l.Provider != updates.KindFile {
			row.Why = "winget matched it to none of its sources, so nothing can say whether a newer one exists. Its publisher's own updater, or a person, has to keep it up to date."
		}
	}
	if !l.Since.IsZero() {
		row.Waiting = text.Ago(now.Sub(l.Since))
	}
	return row
}

// gapsMatching keeps the lines of one reason, or of every reason, whose
// name has the words searched for in it.
func gapsMatching(lines []gapLine, reason, q string) []gapLine {
	var out []gapLine
	for _, l := range lines {
		if reason != "" && l.Reason != reason {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(l.Name), q) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// apiGap is a line as the API gives it.
type apiGap struct {
	Why      string `json:"why"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	Blocked  string `json:"blocked,omitempty"`
	Security bool   `json:"security_fix"`
	Devices  int    `json:"devices"`
	// Since is when the first device first reported it, where that is known.
	Since *time.Time `json:"pending_since,omitempty"`
}

// apiGapOf turns a line into what the API gives.
func apiGapOf(l gapLine) apiGap {
	g := apiGap{Why: l.Reason, Type: l.Provider, Name: l.Name, Version: l.Target, Blocked: l.Blocked, Security: l.Security, Devices: l.Devices}
	if !l.Since.IsZero() {
		since := l.Since.UTC()
		g.Since = &since
	}
	return g
}

// gaps is what nothing installs on the devices an API key is for. The
// policies it is measured against are every policy that is switched on:
// one the key may not see still installs what it installs.
func (v apiView) gaps() *gapSet {
	set, covers := v.p.gaps(v.now)
	if v.g.Key.Scope.limited() {
		return gapsIn(v.devices(), v.p.each, covers, v.p.looseFiles())
	}
	return set
}

// webGaps serves the Not covered page and its spreadsheet.
func (p *Portal) webGaps(mux *http.ServeMux) {
	asked := func(r *http.Request) (string, string) {
		reason := r.URL.Query().Get("why")
		if gapWords(reason) == "" {
			reason = ""
		}
		return reason, strings.ToLower(strings.TrimSpace(text.Clip(r.URL.Query().Get("q"), 200)))
	}
	mux.HandleFunc("GET /not-covered", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		reason, q := asked(r)
		now := time.Now()
		set, covers := p.gaps(now)
		named := gapsMatching(set.Lines, "", q)
		counts := map[string]int{}
		for _, l := range named {
			counts[l.Reason]++
		}
		chips := []chip{{Label: "All", URL: sheetLink("/not-covered", "q", q), Count: len(named), On: reason == ""}}
		for _, why := range gapReasons {
			chips = append(chips, chip{Label: capital(gapWords(why)), URL: sheetLink("/not-covered", "why", why, "q", q), Count: counts[why], On: reason == why})
		}
		lines := gapsMatching(named, reason, "")
		found := len(lines)
		lines, turned := turn(lines, listMost, r)
		rows := make([]gapRow, 0, len(lines))
		for _, l := range lines {
			rows = append(rows, gapRowOf(l, now))
		}
		// Said where the page has nothing to list, so that nothing found
		// is not read as nothing wrong.
		ids, _, _ := overviewOf(p.Devices(), now, "state", "unchecked")
		render(w, "gaps.html", struct {
			view
			Rows               []gapRow
			Chips              []chip
			Why, Query         string
			Found, Total, Most int
			// Devices is how many devices have something nothing installs,
			// Policies how many policies are switched on, and Unchecked how
			// many devices could not check everything.
			Devices, Policies, Unchecked int
			Sheet                        string
			Turn                         turning
		}{p.view(r, "Not covered", "gaps", s), rows, chips, reason, q, found, len(set.Lines), listMost,
			set.Devices, len(covers), len(ids), sheetLink("/not-covered.csv", "why", reason, "q", q), turned})
	}))
	mux.HandleFunc("GET /not-covered.csv", p.signedIn(areaDevices, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		reason, q := asked(r)
		set, _ := p.gaps(time.Now())
		out := sheet(w, "not-covered", "why", "type", "update", "version", "security fix", "devices", "pending since", "what blocks it")
		for _, l := range gapsMatching(set.Lines, reason, q) {
			since, security := "", "no"
			if !l.Since.IsZero() {
				since = l.Since.UTC().Format("2006-01-02")
			}
			if l.Security {
				security = "yes"
			}
			out.Write([]string{gapWords(l.Reason), plain(l.Provider), plain(l.Name), plain(l.Target), security, strconv.Itoa(l.Devices), since, plain(l.Blocked)})
		}
		out.Flush()
	}))
}
