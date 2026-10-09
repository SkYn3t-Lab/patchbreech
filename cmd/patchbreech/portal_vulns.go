// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"net/http"
	"sort"
	"strings"
)

// vuln is one published vulnerability that a pending update fixes
// somewhere: how its publishers rate it, the devices that have the fix
// waiting, and the updates that carry the fix.
type vuln struct {
	ID       string
	Severity string
	Devices  []vulnOn
	Fixes    []string
}

// vulnOn is one device waiting for a fix, and the updates there that fix it.
type vulnOn struct {
	ID, Name string
	Updates  []Update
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
				v.Severity = worse(v.Severity, u.Severity)
				if n := len(v.Devices); n == 0 || v.Devices[n-1].ID != d.ID {
					v.Devices = append(v.Devices, vulnOn{ID: d.ID, Name: d.Name})
				}
				on := &v.Devices[len(v.Devices)-1]
				on.Updates = append(on.Updates, u)
				if !has(v.Fixes, u.Name) {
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
		if severityRank[x.Severity] != severityRank[y.Severity] {
			return severityRank[x.Severity] > severityRank[y.Severity]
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
	return numberCompare(pa[2], pb[2]) > 0
}

// severityLabel is how a rating reads on a page.
func severityLabel(s string) string {
	if s == "" {
		return "not rated"
	}
	return s
}

// vulnsMatching is the vulnerabilities a rating, one device and a search
// leave, in the order they came, and that device's name. Any of the three
// may be empty; the search is lower case already. With a device, each
// vulnerability names that device alone.
func vulnsMatching(all []vuln, rating, only, q string) (rows []vuln, onName string) {
	for _, v := range all {
		if rating != "" && severityLabel(v.Severity) != rating {
			continue
		}
		if only != "" {
			kept := v.Devices[:0:0]
			for _, on := range v.Devices {
				if on.ID == only {
					kept, onName = append(kept, on), on.Name
				}
			}
			if len(kept) == 0 {
				continue
			}
			v.Devices = kept
		}
		if q != "" && !strings.Contains(strings.ToLower(v.ID), q) && !strings.Contains(strings.ToLower(strings.Join(v.Fixes, " ")), q) {
			continue
		}
		rows = append(rows, v)
	}
	return rows, onName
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
				logf("error", "The vulnerabilities of a device could not be read", "why", err.Error())
				on = map[string]bool{}
			}
		}
		rows := vulnLinesMatching(p.vulnLines(), rating, on, q)
		type chip struct {
			Rated string
			Count int
			On    bool
		}
		var chips []chip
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
		render(w, "vulns.html", struct {
			view
			Rows                       []vulnRow
			Chips                      []chip
			Totals                     vulnTotals
			Query, Rated, Only, OnName string
			Found, Most                int
			// Sheet is the spreadsheet of what the filters leave.
			Sheet string
			// Turn is where the page stands in the list.
			Turn turning
		}{p.view(r, "Vulnerabilities", "vulns", s), p.vulnRows(shown, only, onName), chips, totals, q, rating, only, onName, len(rows), most, sheetLink("/vulnerabilities.csv", "rated", rating, "device", only, "q", q), turned})
	}))
	mux.HandleFunc("GET /vulnerabilities.csv", p.signedIn(areaVulns, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		out := sheet(w, "vulnerabilities", "vulnerability", "rated", "device", "kind", "update", "installed", "available", "installing takes")
		all, _ := p.vulns()
		rows, _ := vulnsMatching(all, r.URL.Query().Get("rated"), r.URL.Query().Get("device"), strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))))
		for _, v := range rows {
			for _, on := range v.Devices {
				for _, u := range on.Updates {
					takes := ""
					if u.Blocked == "" {
						takes = impactOf(u).Class()
					}
					out.Write([]string{v.ID, severityLabel(v.Severity), plain(on.Name), plain(u.Provider), plain(u.Name), plain(u.Current), plain(u.Target), takes})
				}
			}
		}
		out.Flush()
	}))
}
