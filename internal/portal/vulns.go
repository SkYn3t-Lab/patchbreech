// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/csv"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// vuln is one published vulnerability that a pending update fixes
// somewhere: how its publishers rate it, the devices that have the fix
// waiting, and the updates that carry the fix.
type vuln struct {
	ID       string
	Severity string
	Devices  []vulnOn
	Fixes    []string
	// Exploited says that attackers are known to use it.
	Exploited bool
	// Likely is how likely it is to be attacked, when it has a score.
	Likely *updates.Likelihood
}

// vulnOn is one device waiting for a fix, and the updates there that fix it.
type vulnOn struct {
	ID, Name string
	Updates  []model.Update
}

// vulnTotals is the whole picture in four numbers and a count by rating.
type vulnTotals struct {
	Vulns, Devices, Updates int
	// Stated is how many pending updates say what they fix; Silent is how
	// many security fixes do not.
	Silent int
	By     map[string]int
}

// vulnsOf turns the devices' latest reports into the vulnerabilities their
// pending updates fix, the worst rated first, then the most widespread.
func vulnsOf(devices []Device) ([]vuln, vulnTotals) { return vulnsIn(devices, eachAsHeld) }

// vulnsIn is vulnsOf with the way to go through the devices.
func vulnsIn(devices []Device, each eachDevice) ([]vuln, vulnTotals) {
	found := map[string]*vuln{}
	totals := vulnTotals{By: map[string]int{}}
	waiting := map[string]bool{}
	each(devices, func(d *Device) {
		if d.Revoked || d.Report == nil {
			return
		}
		for _, u := range d.pending() {
			if u.Target == "" {
				continue
			}
			if len(u.CVEs) == 0 {
				if u.Security {
					totals.Silent++
				}
				continue
			}
			totals.Updates++
			waiting[d.ID] = true
			for _, id := range u.CVEs {
				v := found[id]
				if v == nil {
					v = &vuln{ID: id}
					found[id] = v
				}
				v.Severity = updates.Worse(v.Severity, u.Severity)
				if n := len(v.Devices); n == 0 || v.Devices[n-1].ID != d.ID {
					v.Devices = append(v.Devices, vulnOn{ID: d.ID, Name: d.Name})
				}
				on := &v.Devices[len(v.Devices)-1]
				on.Updates = append(on.Updates, u)
				if !model.Has(v.Fixes, u.Name) {
					v.Fixes = append(v.Fixes, u.Name)
				}
			}
		}
	})
	rows := make([]vuln, 0, len(found))
	for _, v := range found {
		sort.Slice(v.Devices, func(a, b int) bool { return strings.ToLower(v.Devices[a].Name) < strings.ToLower(v.Devices[b].Name) })
		sort.Strings(v.Fixes)
		rows = append(rows, *v)
		totals.By[v.Severity]++
	}
	sort.Slice(rows, func(a, b int) bool {
		x, y := rows[a], rows[b]
		if updates.SeverityRank[x.Severity] != updates.SeverityRank[y.Severity] {
			return updates.SeverityRank[x.Severity] > updates.SeverityRank[y.Severity]
		}
		if len(x.Devices) != len(y.Devices) {
			return len(x.Devices) > len(y.Devices)
		}
		return cveNewer(x.ID, y.ID)
	})
	totals.Vulns, totals.Devices = len(rows), len(waiting)
	return rows, totals
}

// cveNewer orders two CVE numbers, the later year and the higher number first.
func cveNewer(a, b string) bool {
	pa, pb := strings.SplitN(a, "-", 3), strings.SplitN(b, "-", 3)
	if len(pa) != 3 || len(pb) != 3 {
		return a > b
	}
	if pa[1] != pb[1] {
		return pa[1] > pb[1]
	}
	return model.NumberCompare(pa[2], pb[2]) > 0
}

// severityLabel is how a rating reads on a page.
func severityLabel(s string) string {
	if s == "" {
		return "not rated"
	}
	return s
}

// webVulns serves the Vulnerabilities page and its spreadsheet.
func (p *Portal) webVulns(mux *http.ServeMux) {
	mux.HandleFunc("GET /vulnerabilities", p.signedIn(areaVulns, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		rating := r.URL.Query().Get("rated")
		only := r.URL.Query().Get("device")
		totals := p.vulnTotals()
		var on map[string]bool
		onName := ""
		if only != "" {
			var err error
			if on, onName, err = p.store.vulnsOn(only); err != nil {
				logs.Logf("error", "The vulnerabilities of a device could not be read", "why", err.Error())
				on = map[string]bool{}
			}
		}
		by := r.URL.Query().Get("by")
		rows := vulnLinesBy(by, vulnLinesMatching(p.vulnLines(), rating, on, q))
		type chip struct {
			Rated string
			Count int
			On    bool
		}
		var chips []chip
		exploited := 0
		for _, v := range p.vulnLines() {
			if v.Exploited {
				exploited++
			}
		}
		if exploited > 0 {
			chips = append(chips, chip{ratedExploited, exploited, rating == ratedExploited})
		}
		for _, name := range []string{"critical", "important", "moderate", "low", "not rated"} {
			key := name
			if name == "not rated" {
				key = ""
			}
			if totals.By[key] > 0 {
				chips = append(chips, chip{name, totals.By[key], rating == name})
			}
		}
		// A long-unpatched machine can have thousands waiting.
		const most = 300
		shown, turned := turn(rows, most, r)
		v := p.view(r, "Vulnerabilities", "vulns", s)
		render(w, "vulns.html", struct {
			view
			Rows                       []vulnLine
			Chips                      []chip
			Totals                     vulnTotals
			Query, Rated, Only, OnName string
			// By is the order asked for, and Scored says there are scores.
			By          string
			Scored      bool
			Found, Most int
			// Sheet is the spreadsheet of what the filters leave.
			Sheet string
			// Turn is where the page stands in the list.
			Turn turning
			// Open is those nobody has published a fix for.
			Open openShown
		}{v, shown, chips, totals, q, rating, only, onName, by, p.likelihoods().Len() > 0, len(rows), most, sheetLink("/vulnerabilities.csv", "rated", rating, "device", only, "q", q, "by", by), turned, p.openPage(r, v, only, rating, q)})
	}))
	mux.HandleFunc("GET /vulnerabilities.csv", p.signedIn(areaVulns, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		// The lines the page's filters leave, and for a few of them at a
		// time the updates that fix them and the devices those wait on,
		// asked of the database: nothing is held but what is being written.
		only := r.URL.Query().Get("device")
		var on map[string]bool
		if only != "" {
			var err error
			if on, _, err = p.store.vulnsOn(only); err != nil {
				logs.Logf("error", "What waits on a device could not be read", "why", err.Error())
				http.Error(w, "The vulnerabilities could not be read just now. Nothing was changed; try again in a moment.", http.StatusServiceUnavailable)
				return
			}
		}
		rows := vulnLinesBy(r.URL.Query().Get("by"), vulnLinesMatching(p.vulnLines(), r.URL.Query().Get("rated"), on, strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))))
		var out *csv.Writer
		for from := 0; from < len(rows) || out == nil; from += vulnFixesAtOnce {
			some := rows[min(from, len(rows)):min(from+vulnFixesAtOnce, len(rows))]
			ids := make([]string, len(some))
			for i, v := range some {
				ids[i] = v.ID
			}
			fixes, err := p.store.vulnFixes(ids, only)
			if err != nil {
				logs.Logf("error", "The updates that fix vulnerabilities could not be read", "why", err.Error())
				if out == nil {
					http.Error(w, "The vulnerabilities could not be read just now. Nothing was changed; try again in a moment.", http.StatusServiceUnavailable)
					return
				}
				// Part of it is sent already. A spreadsheet that stops
				// short and looks whole is worse than a download that
				// fails, so the connection is broken off.
				out.Flush()
				panic(http.ErrAbortHandler)
			}
			if out == nil {
				out = sheet(w, "vulnerabilities", "vulnerability", "rated", "device", "kind", "update", "installed", "available", "installing takes", "exploited in the wild", "likelihood of attack within 30 days (EPSS)")
			}
			for _, v := range some {
				likely := ""
				if v.Likely != nil {
					likely = strconv.FormatFloat(float64(v.Likely.Score), 'f', 5, 32)
				}
				for _, f := range fixes[v.ID] {
					out.Write([]string{v.ID, severityLabel(v.Severity), plain(f.Device), plain(f.Provider), plain(f.Name), plain(f.Current), plain(f.Target), f.Takes, map[bool]string{true: "yes"}[v.Exploited], likely})
				}
			}
		}
		out.Flush()
	}))
}
