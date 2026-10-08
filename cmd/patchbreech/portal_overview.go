// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"net/http"
	"sort"
	"time"
)

// overview is the state of every device at a glance: how many are current,
// what is pending and of what kind, and how recent work went.
type overview struct {
	Devices, Current, Pending, Security, Restart, Silent, Waiting int
	// Vulns is how many published vulnerabilities have a fix pending.
	Vulns int
	// Reporting is how many devices the share that is current is out of.
	Reporting int
	Updates   int
	Kinds     []overviewCount
	Systems   []overviewCount
	Most      []deviceRow
	// Runs in the last seven days.
	Done, Failed, Open int
}

// overviewCount is one line of a breakdown.
type overviewCount struct {
	Name             string
	Updates, Devices int
}

func buildOverview(devices []Device, tasks []Task, vulns int, now time.Time) overview {
	var o overview
	rows, _ := deviceRows(devices, now)
	o.Vulns = vulns
	kinds, systems := map[string]*overviewCount{}, map[string]*overviewCount{}
	for i := range devices {
		d, row := &devices[i], rows[i]
		if d.Revoked {
			continue
		}
		o.Devices++
		switch {
		case !row.Reported:
			o.Waiting++
			continue
		case row.State == "not reporting":
			o.Silent++
		}
		o.Reporting++
		if row.Pending == 0 && !row.Reboot {
			o.Current++
		}
		if row.Pending > 0 {
			o.Pending++
		}
		if row.Security > 0 {
			o.Security++
		}
		if row.Reboot {
			o.Restart++
		}
		o.Updates += row.Pending
		system := systems[d.Report.OS]
		if system == nil {
			system = &overviewCount{Name: d.Report.OS}
			systems[d.Report.OS] = system
		}
		system.Devices++
		system.Updates += row.Pending
		has := map[string]bool{}
		for _, u := range d.Report.Updates {
			if u.Blocked != "" {
				continue
			}
			kind := kinds[u.Provider]
			if kind == nil {
				kind = &overviewCount{Name: u.Provider}
				kinds[u.Provider] = kind
			}
			kind.Updates++
			if !has[u.Provider] {
				has[u.Provider] = true
				kind.Devices++
			}
		}
		if row.Pending > 0 {
			o.Most = append(o.Most, row)
		}
	}
	for _, k := range kinds {
		o.Kinds = append(o.Kinds, *k)
	}
	for _, s := range systems {
		o.Systems = append(o.Systems, *s)
	}
	sort.Slice(o.Kinds, func(a, b int) bool {
		return o.Kinds[a].Updates > o.Kinds[b].Updates || o.Kinds[a].Updates == o.Kinds[b].Updates && o.Kinds[a].Name < o.Kinds[b].Name
	})
	sort.Slice(o.Systems, func(a, b int) bool { return o.Systems[a].Name < o.Systems[b].Name })
	sort.Slice(o.Most, func(a, b int) bool {
		return o.Most[a].Pending > o.Most[b].Pending || o.Most[a].Pending == o.Most[b].Pending && o.Most[a].Name < o.Most[b].Name
	})
	if len(o.Most) > 5 {
		o.Most = o.Most[:5]
	}
	for _, t := range tasks {
		if now.Sub(t.Created) > 7*24*time.Hour {
			continue
		}
		switch t.State {
		case "done":
			o.Done++
		case "queued", "running", "held":
			o.Open++
		default:
			o.Failed++
		}
	}
	return o
}

// webOverview serves the overview page.
func (p *Portal) webOverview(mux *http.ServeMux) {
	mux.HandleFunc("GET /overview", p.signedIn(areaOverview, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		_, tasks, _, _, _ := p.snapshot()
		_, known := p.vulns()
		render(w, "overview.html", struct {
			view
			overview
		}{p.view(r, "Overview", "overview", s), buildOverview(p.Devices(), tasks, known.Vulns, time.Now())})
	}))
}
