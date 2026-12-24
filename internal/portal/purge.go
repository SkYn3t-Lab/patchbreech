// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Cleaning up by rule. The Settings page has rules that end or remove
// things nobody uses any more. Two are switched off until their owner sets
// them; the third, which removes a device some time after its access was
// ended, is in force from the start and can be switched off.
// They act in the portal's daily pass, which runs after midnight and when the
// portal starts, and never at the moment they are saved: the page says what the next pass would take, so that a
// number typed wrong can be put right before it has done anything. Every
// thing a rule takes is written to the activity record.

// purged is what the rules take, or would take.
type purged struct {
	// Devices are the names of the devices whose access ends.
	Devices []string
	// Jobs is how many finished one-time jobs go, and Runs how many runs
	// of theirs go with them.
	Jobs, Runs int
	// Removed are the names of the devices that are removed altogether,
	// those they looked after among them.
	Removed []string
}

// lastHeard is when a device was last heard from: its last report, or its
// enrollment when it has never reported.
func lastHeard(d *Device) time.Time {
	if d.LastSeen.IsZero() {
		return d.Enrolled
	}
	return d.LastSeen
}

// purge applies the rules as they stand at a moment, or with dry only says
// what they would do. Callers hold the lock.
func (p *Portal) purge(now time.Time, dry bool) purged {
	cfg := p.cfg()
	var out purged
	if n := cfg.SilentEndDays; n > 0 {
		cut := now.AddDate(0, 0, -n)
		var ids []string
		for id, d := range p.devices {
			if !d.Revoked && lastHeard(d).Before(cut) {
				ids = append(ids, id)
			}
		}
		// By name, so that the record reads the same whatever order the
		// devices were found in.
		sort.Slice(ids, func(a, b int) bool { return p.devices[ids[a]].Name < p.devices[ids[b]].Name })
		for _, id := range ids {
			d := p.devices[id]
			out.Devices = append(out.Devices, d.Name)
			if dry {
				continue
			}
			silent := int(now.Sub(lastHeard(d)).Hours() / 24)
			d.Revoked, d.Ended = true, now
			p.note("portal", fmt.Sprintf("Ended access for device %s, which had not been heard from for %d days: the Settings page says to after %d", d.Name, silent, n))
			p.saveDevice(d)
		}
	}
	if n := cfg.OneTimeJobDays; n > 0 {
		cut := now.AddDate(0, 0, -n)
		// A job goes only when no run of it is still open.
		open, runs := map[string]bool{}, map[string][]string{}
		for id, t := range p.tasks {
			if t.State == "queued" || t.State == "running" || t.State == "held" {
				open[t.JobID] = true
			}
			runs[t.JobID] = append(runs[t.JobID], id)
		}
		for id, j := range p.jobs {
			if j.Policy || j.When == "recurring" || j.LastRun.IsZero() || !j.LastRun.Before(cut) || open[id] {
				continue
			}
			out.Jobs++
			out.Runs += len(runs[id])
			if dry {
				continue
			}
			for _, t := range runs[id] {
				delete(p.tasks, t)
				p.drop("tasks", t)
			}
			delete(p.jobs, id)
			p.drop("jobs", id)
		}
		if !dry && out.Jobs > 0 {
			p.note("portal", fmt.Sprintf("Removed %s that ran once and finished more than %d days ago, with %s: the Settings page says to", text.Plural(out.Jobs, "job"), n, text.Plural(out.Runs, "run")))
		}
	}
	if n := cfg.EndedRemoveDays; n > 0 {
		cut := now.AddDate(0, 0, -n)
		var ids []string
		for id, d := range p.devices {
			if !d.Revoked {
				continue
			}
			if d.Ended.IsZero() {
				// Ended before the portal kept the day: it counts from
				// now, the first time the portal looks.
				if !dry {
					d.Ended = now
					p.saveDevice(d)
				}
				continue
			}
			if d.Ended.Before(cut) {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(a, b int) bool { return p.devices[ids[a]].Name < p.devices[ids[b]].Name })
		for _, id := range ids {
			d := p.devices[id]
			if d == nil {
				continue // looked after by one that went before it
			}
			for _, name := range p.removeDevice(d, dry, fmt.Sprintf("its access was ended %d days ago, and the Settings page says to after %d", int(now.Sub(d.Ended).Hours()/24), n)) {
				out.Removed = append(out.Removed, name)
			}
		}
		if dry {
			// A dry pass removes nothing, so a device looked after by two
			// that go would be named twice.
			sort.Strings(out.Removed)
			out.Removed = slices.Compact(out.Removed)
		}
	}
	return out
}

// removeDevice takes a device out of the portal altogether, with its runs
// and with every device it looked after, which nothing can ever report for
// again; with dry it only says what would go. It returns the names of the
// devices that go, the device's own first. Callers hold the lock.
func (p *Portal) removeDevice(d *Device, dry bool, why string) []string {
	names := []string{d.Name}
	var children []*Device
	for _, c := range p.devices {
		if c.Parent == d.ID {
			children = append(children, c)
		}
	}
	sort.Slice(children, func(a, b int) bool { return children[a].Name < children[b].Name })
	for _, c := range children {
		names = append(names, c.Name)
	}
	if dry {
		return names
	}
	for _, c := range children {
		p.removeOne(c, "the device that looked after it, "+d.Name+", was removed")
	}
	p.removeOne(d, why)
	return names
}

// removeOne is removeDevice for one device and nothing it looked after.
func (p *Portal) removeOne(d *Device, why string) {
	runs := 0
	for id, t := range p.tasks {
		if t.DeviceID == d.ID {
			delete(p.tasks, id)
			p.drop("tasks", id)
			runs++
		}
	}
	delete(p.devices, d.ID)
	p.drop("devices", d.ID)
	// What is kept from the devices' reports is made again without it.
	p.reportsNow++
	p.note("portal", fmt.Sprintf("Removed device %s (%s) with %s: %s", d.Name, d.ID, text.Plural(runs, "run"), why))
}

// removalOf says, for a device's page, what the rule that removes ended
// devices means for one device: days is the rule, zero when it is switched
// off; ended is the day its access was ended, and removed the day it will
// be removed, each empty when not known or not to happen.
func removalOf(d Device, days int) (ended, removed string) {
	const day = "2 January 2006"
	if !d.Revoked || d.Ended.IsZero() {
		return "", ""
	}
	ended = d.Ended.Local().Format(day)
	if days > 0 {
		removed = d.Ended.AddDate(0, 0, days).Local().Format(day)
	}
	return ended, removed
}

// PurgePreview says what the cleaning-up rules would take if the daily pass
// ran now, in words for the Settings page; nothing when no rule is set.
func (p *Portal) PurgePreview() string {
	p.mu.Lock()
	cfg := p.cfg()
	would := p.purge(time.Now(), true)
	p.done()
	if cfg.SilentEndDays == 0 && cfg.OneTimeJobDays == 0 && cfg.EndedRemoveDays == 0 {
		return ""
	}
	said := "These rules act in the portal's daily pass, in the first minutes after midnight and when the portal is started, never at the moment they are saved. If that pass ran now, "
	var parts []string
	if cfg.SilentEndDays > 0 {
		part := "it would end the access of " + text.Plural(len(would.Devices), "device")
		if n := len(would.Devices); n > 0 {
			shown := would.Devices
			if n > 5 {
				shown = shown[:5]
			}
			part += " ("
			for i, name := range shown {
				if i > 0 {
					part += ", "
				}
				part += name
			}
			if n > 5 {
				part += " and " + strconv.Itoa(n-5) + " more"
			}
			part += ")"
		}
		parts = append(parts, part)
	}
	if cfg.OneTimeJobDays > 0 {
		parts = append(parts, "it would remove "+text.Plural(would.Jobs, "finished job")+" and "+text.Plural(would.Runs, "run")+" of theirs")
	}
	if cfg.EndedRemoveDays > 0 {
		part := "it would remove " + text.Plural(len(would.Removed), "device") + " altogether"
		if n := len(would.Removed); n > 0 {
			shown := would.Removed
			if n > 5 {
				shown = shown[:5]
			}
			part += " (" + strings.Join(shown, ", ")
			if n > 5 {
				part += " and " + strconv.Itoa(n-5) + " more"
			}
			part += ")"
		}
		parts = append(parts, part)
	}
	for i, part := range parts {
		if i > 0 {
			said += ", and "
		}
		said += part
	}
	return said + "."
}
