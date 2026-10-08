// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"sort"
	"strconv"
	"time"
)

// Cleaning up by rule. The Settings page has rules that end or remove
// things nobody uses any more, each switched off until its owner sets it.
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
}

// lastHeard is when a device was last heard from: its last report, or its
// enrolment when it has never reported.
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
			d.Revoked = true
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
			p.note("portal", fmt.Sprintf("Removed %s that ran once and finished more than %d days ago, with %s: the Settings page says to", plural(out.Jobs, "job"), n, plural(out.Runs, "run")))
		}
	}
	return out
}

// PurgePreview says what the cleaning-up rules would take if the daily pass
// ran now, in words for the Settings page; nothing when no rule is set.
func (p *Portal) PurgePreview() string {
	p.mu.Lock()
	cfg := p.cfg()
	would := p.purge(time.Now(), true)
	p.done()
	if cfg.SilentEndDays == 0 && cfg.OneTimeJobDays == 0 {
		return ""
	}
	said := "These rules act in the portal's daily pass, in the first minutes after midnight and when the portal is started, never at the moment they are saved. If that pass ran now, "
	var parts []string
	if cfg.SilentEndDays > 0 {
		part := "it would end the access of " + plural(len(would.Devices), "device")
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
		parts = append(parts, "it would remove "+plural(would.Jobs, "finished job")+" and "+plural(would.Runs, "run")+" of theirs")
	}
	for i, part := range parts {
		if i > 0 {
			said += ", and "
		}
		said += part
	}
	return said + "."
}
