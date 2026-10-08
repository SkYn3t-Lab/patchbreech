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
	// Security is how many of the devices have a security fix pending.
	Security int
}

// overviewMost is how many tags of a group the Overview page counts by.
const overviewMost = 50

// overviewGroups is the groups the tags on devices are in, by name, and
// for one of them every tag of it with the devices that carry it, their
// pending updates and how many have a security fix pending: the tags with
// the most pending first. A device whose access has ended, or that has
// not reported, is not counted, as nowhere on the page.
func overviewGroups(devices []Device, now time.Time, group string) ([]string, []overviewCount) {
	rows, _ := deviceRows(devices, now)
	groups, tags := map[string]bool{}, map[string]*overviewCount{}
	for i := range devices {
		d, row := &devices[i], rows[i]
		if d.Revoked || !row.Reported {
			continue
		}
		for _, name := range d.Tags {
			g := tagGroup(name)
			if g == "" {
				continue
			}
			groups[g] = true
			if g != group {
				continue
			}
			c := tags[name]
			if c == nil {
				c = &overviewCount{Name: name}
				tags[name] = c
			}
			c.Devices++
			c.Updates += row.Pending
			if row.Security > 0 {
				c.Security++
			}
		}
	}
	names := make([]string, 0, len(groups))
	for g := range groups {
		names = append(names, g)
	}
	sort.Strings(names)
	counts := make([]overviewCount, 0, len(tags))
	for _, c := range tags {
		counts = append(counts, *c)
	}
	sort.Slice(counts, func(a, b int) bool {
		if counts[a].Updates != counts[b].Updates {
			return counts[a].Updates > counts[b].Updates
		}
		return counts[a].Name < counts[b].Name
	})
	return names, counts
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
		// The page also counts by the tags of one group: the one asked
		// for, or the first there is.
		devices, now := p.Devices(), time.Now()
		by := clip(r.URL.Query().Get("by"), 40)
		groups, counts := overviewGroups(devices, now, by)
		if by == "" && len(groups) > 0 {
			by = groups[0]
			_, counts = overviewGroups(devices, now, by)
		}
		tags := len(counts)
		if len(counts) > overviewMost {
			counts = counts[:overviewMost]
		}
		_, life := supportOf(devices, now)
		// The groups are chosen between while they are few; beyond that
		// one is asked for by name.
		var listed []string
		if len(groups) <= pickAll {
			listed = groups
		}
		render(w, "overview.html", struct {
			view
			overview
			// By is the group the page counts by, Groups the groups there
			// are when they are few enough to list and GroupsFound how
			// many there are, ByTag the tags of By with the most pending
			// first, Tags how many tags By has and TagsMost how many the
			// page shows.
			By                          string
			Groups                      []string
			ByTag                       []overviewCount
			GroupsFound, Tags, TagsMost int
			// Unsupported is how many devices run a system whose
			// publisher's support has ended.
			Unsupported int
		}{p.view(r, "Overview", "overview", s), buildOverview(devices, tasks, known.Vulns, now), by, listed, counts, len(groups), tags, overviewMost, life[LifeEnded]})
	}))
}
