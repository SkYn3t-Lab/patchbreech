// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"sort"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// overview is the state of every device at a glance: how many are current,
// what is pending and of what kind, and how recent work went. It is the
// part of the Dashboard page that says how things stand now, and what the
// API answers at /api/v2/overview.
type overview struct {
	Devices, Current, Pending, Security, Restart, Silent, Waiting int
	// Vulns is how many published vulnerabilities have a fix pending.
	Vulns int
	// Reporting is how many devices the share that is current is out of.
	Reporting int
	Updates   int
	Kinds     []overviewCount
	// Takes is the pending updates by what installing each takes, of the
	// same devices as every other count here: the ones reporting now.
	Takes   map[string]int
	Systems []overviewCount
	Most    []deviceRow
	// Unchecked is how many could not check some kind of update.
	Unchecked int
	// Stuck is on how many an update has waited StuckDays days or longer,
	// and Policies how many policies are not doing their work.
	Stuck, StuckDays, Policies int
	// Uncovered is on how many something is pending that nothing
	// installs (gaps.go).
	Uncovered int
	// Late is how many security fixes are past their deadline (fixes.go),
	// and HoldsDue how many holds are to be looked at again.
	Late, HoldsDue int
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

// overviewGroups is the groups the tags on devices are in, by name, and
// for each of them every tag of it with the devices that carry it, their
// pending updates and how many have a security fix pending: the tags with
// the most pending first. It is made in one pass over the devices,
// whichever group is then shown. A device whose access has ended, or that
// has not reported, is not counted, as nowhere on the page.
func overviewGroups(devices []Device, now time.Time) ([]string, map[string][]overviewCount) {
	rows, _ := deviceRows(devices, now)
	tags := map[string]*overviewCount{}
	for i := range devices {
		d, row := &devices[i], rows[i]
		if d.Revoked || !reportingNow(row) {
			continue
		}
		for _, name := range d.Tags {
			if tagGroup(name) == "" {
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
	by := map[string][]overviewCount{}
	for name, c := range tags {
		by[tagGroup(name)] = append(by[tagGroup(name)], *c)
	}
	names := make([]string, 0, len(by))
	for g, counts := range by {
		names = append(names, g)
		sort.Slice(counts, func(a, b int) bool {
			if counts[a].Updates != counts[b].Updates {
				return counts[a].Updates > counts[b].Updates
			}
			return counts[a].Name < counts[b].Name
		})
	}
	sort.Strings(names)
	return names, by
}

func buildOverview(devices []Device, tasks []model.Task, vulns int, now time.Time) overview {
	return buildOverviewWith(devices, tasks, vulns, now, 0)
}

// buildOverviewWith is buildOverview that also counts the devices on which
// an update has waited for at least stuckDays days.
func buildOverviewWith(devices []Device, tasks []model.Task, vulns int, now time.Time, stuckDays int) overview {
	o := overview{Takes: map[string]int{}, StuckDays: stuckDays}
	rows, _ := deviceRows(devices, now)
	markStuck(rows, stuckDays)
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
			// Counted as that and as nothing else: what its last report
			// said is not known to be so any more.
			o.Silent++
			continue
		}
		o.Reporting++
		if row.current() {
			o.Current++
		}
		if row.Unchecked > 0 {
			o.Unchecked++
		}
		if row.Stuck {
			o.Stuck++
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
		sum := d.Report.Summed()
		for class, n := range sum.Takes {
			o.Takes[class] += n
		}
		for name, n := range sum.Kinds {
			kind := kinds[name]
			if kind == nil {
				kind = &overviewCount{Name: name}
				kinds[name] = kind
			}
			kind.Updates += n
			kind.Devices++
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

// overviewStates are the counts of devices at the head of the Dashboard
// page, by the word an address names each with, and what the Devices page
// says of the devices of each.
var overviewStates = map[string]string{
	"joined": "whose access has not ended", "reporting": "that report", "current": "up to date", "pending": "with updates pending",
	"security": "with security fixes pending", "restart": "needing a restart", "silent": "that have stopped reporting", "waiting": "waiting for their first report",
	"unchecked": "on which some kind of update could not be checked",
	"stuck":     "on which an update has waited too long",
}

// overviewOf is the devices one count of the Dashboard page stands for, by
// ID, and the words the Devices page says of them: a count at its head
// (state), a kind of update some of them have pending (kind) or the system
// they run (system). Each is counted here exactly as buildOverview counts
// it, so the count and the list it leads to cannot disagree.
func overviewOf(devices []Device, now time.Time, by, what string) (map[string]bool, string, bool) {
	return overviewOfWith(devices, now, by, what, 0)
}

// overviewOfWith is overviewOf with the days after which an update has
// waited too long, which the count "stuck" goes by.
func overviewOfWith(devices []Device, now time.Time, by, what string, stuckDays int) (map[string]bool, string, bool) {
	var words string
	var counted func(d *Device, row deviceRow) bool
	switch {
	case by == "state" && overviewStates[what] != "":
		words = overviewStates[what]
		counted = func(d *Device, row deviceRow) bool {
			switch what {
			case "joined":
				return true
			case "waiting":
				return !row.Reported
			case "current":
				return reportingNow(row) && row.current()
			case "unchecked":
				return reportingNow(row) && row.Unchecked > 0
			case "stuck":
				return reportingNow(row) && row.Stuck
			case "pending":
				return reportingNow(row) && row.Pending > 0
			case "security":
				return reportingNow(row) && row.Security > 0
			case "restart":
				return reportingNow(row) && row.Reboot
			case "silent":
				return row.Reported && row.State == "not reporting"
			}
			return reportingNow(row)
		}
	case by == "kind" && what != "":
		words = "with a pending update of the kind " + what
		counted = func(d *Device, row deviceRow) bool {
			if !reportingNow(row) {
				return false
			}
			_, has := d.Report.Summed().Kinds[what]
			return has
		}
	case by == "system" && what != "":
		words = "running " + what
		counted = func(d *Device, row deviceRow) bool { return reportingNow(row) && d.Report.OS == what }
	default:
		return nil, "", false
	}
	ids := map[string]bool{}
	rows, _ := deviceRows(devices, now)
	markStuck(rows, stuckDays)
	for i := range devices {
		if d := &devices[i]; !d.Revoked && counted(d, rows[i]) {
			ids[d.ID] = true
		}
	}
	return ids, words, true
}

// reportingNow says whether a device is reporting: it has reported, and
// has not since missed the scans that make it one that stopped. Every
// count of the Dashboard page but "devices", "stopped reporting" and
// "waiting for a first report" is of these, so that the counts add up
// (reporting, stopped and waiting are every device) and none of them
// rests on a report nobody knows to be true any more.
func reportingNow(row deviceRow) bool {
	return row.Reported && row.State != "not reporting"
}
