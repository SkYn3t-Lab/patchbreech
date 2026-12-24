// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// pendingSum is what the pages about many devices need of one device's
// pending updates: a handful of counts, where the list they are counted
// from is hundreds of entries. It is worked out once, when a report is
// taken and when a device is read back from the store, so that the list
// of devices, the overview and the rules of tags need no device's list.
type pendingSum struct {
	// Unblocked is every update that nothing holds back, Security how many
	// of those are security fixes, and Blocked the ones held back: what
	// the list of devices shows for each.
	Unblocked, Security, Blocked int
	// Unfinished is the packages whose installation did not finish. A
	// device with one is not up to date, whatever else it has pending.
	Unfinished int
	// Installable is the unblocked updates that name the version they
	// bring, which is what can be installed, and InstallableSecurity the
	// security fixes among them: what a rule about pending updates asks.
	Installable, InstallableSecurity int
	// Kinds counts the unblocked updates by kind, and Takes the
	// installable ones by what installing them takes on this device.
	Kinds, Takes map[string]int
	// Chosen counts the installable updates by kind, by what installing
	// takes and by whether they are security fixes (chosenKey): what a
	// job that chooses by those three would install here.
	Chosen map[string]int
}

// chosenKey is the name of one of pendingSum.Chosen's counts.
func chosenKey(kind, class string, security bool) string {
	if security {
		return kind + "|" + class + "|s"
	}
	return kind + "|" + class + "|"
}

// countable says the selection chooses by nothing but the kind of an
// update, what installing it takes and whether it is a security fix, so
// that what it would install on a device is in the device's counts. A
// choice by name, a list of names never to install, or a wait since an
// update was first seen needs the device's list.
func (s Selection) countable(minAgeDays int) bool {
	mode, _, _ := strings.Cut(s.Mode, "+")
	return (mode == "all" || mode == "security" || mode == "none" || mode == "") && len(s.Exclude) == 0 && len(s.Young) == 0 && minAgeDays <= 0
}

// count is how many updates a countable selection would install on a
// device with these counts: what pick would choose from its list.
func (s Selection) count(sum *pendingSum) int {
	mode, _, _ := strings.Cut(s.Mode, "+")
	if mode != "all" && mode != "security" {
		return 0
	}
	only, n := s.narrowing(), 0
	for key, have := range sum.Chosen {
		kind, rest, _ := strings.Cut(key, "|")
		class, security, _ := strings.Cut(rest, "|")
		if len(s.Providers) > 0 && !has(s.Providers, kind) {
			continue
		}
		if mode == "security" && security == "" {
			continue
		}
		if only == "routine" && class != impactRoutine || only == "no-hands" && class != impactRoutine && class != impactRestart || only != "" && only != "routine" && only != "no-hands" {
			continue
		}
		n += have
	}
	return n
}

// pendingSumOf counts a list.
func pendingSumOf(updates []Update) *pendingSum {
	s := &pendingSum{Kinds: map[string]int{}, Takes: map[string]int{}, Chosen: map[string]int{}}
	for i := range updates {
		u := &updates[i]
		// A package whose installation did not finish is counted by
		// itself: it is no update, pending or held back.
		if u.Unfinished {
			s.Unfinished++
			continue
		}
		if u.Blocked != "" {
			s.Blocked++
			continue
		}
		s.Unblocked++
		s.Kinds[u.Provider]++
		if u.Security {
			s.Security++
		}
		if u.Target != "" {
			s.Installable++
			if u.Security {
				s.InstallableSecurity++
			}
			class := impactOf(*u).Class()
			s.Takes[class]++
			s.Chosen[chosenKey(u.Provider, class, u.Security)]++
		}
	}
	return s
}

// sum is the counts of the report's pending updates: the ones kept with
// it, or, for a report that came without, the ones its list gives. Nothing
// is written, so any number of readers may ask at once.
func (r *Report) sum() *pendingSum {
	if r == nil {
		return pendingSumOf(nil)
	}
	if r.Sum != nil {
		return r.Sum
	}
	return pendingSumOf(r.Updates)
}

// eachDevice calls fn for each of some devices in turn, with the device's
// list of pending updates there to be read (Device.pending) for as long
// as fn runs and no longer. Everything that goes through the lists of many
// devices does it through one of these, which is the one place that has
// to change when the lists are no longer held for every device.
type eachDevice func(devices []Device, fn func(d *Device))

// eachAsHeld is eachDevice for devices that hold their lists.
func eachAsHeld(devices []Device, fn func(d *Device)) {
	for i := range devices {
		fn(&devices[i])
	}
}

// each is eachDevice for the portal's devices, which do not hold their
// lists: each is read from the store for as long as fn runs. A list that
// cannot be read is said to be so in the log, and its device is given
// with none.
func (p *Portal) each(devices []Device, fn func(d *Device)) {
	for at := 0; at < len(devices); at += eachReads {
		some := devices[at:min(at+eachReads, len(devices))]
		var ids []string
		for i := range some {
			if r := some[i].Report; r != nil && r.Listless {
				ids = append(ids, some[i].ID)
			}
		}
		lists, seen, err := p.store.pendingOfMany(ids)
		if err != nil {
			logs.Logf("error", "The pending updates of some devices could not be read", "devices", len(ids), "why", err.Error())
		}
		for i := range some {
			d := &some[i]
			if d.Report == nil || !d.Report.Listless {
				fn(d)
				continue
			}
			with, report := *d, *d.Report
			report.Updates, report.Listless = lists[d.ID], false
			with.Report, with.Seen = &report, seen[d.ID]
			fn(&with)
		}
	}
}

// eachReads is how many devices' lists each reads from the store at once:
// enough that a thousand devices are ten readings, and few enough that
// what is held meanwhile is small.
const eachReads = 100

// listed is the device with its list of pending updates, and when each
// was first seen, there to be read. Everything that reads the list of one
// device asks for the device here first.
//
// The portal lets a device's list go once it is written (unlist), so for
// most devices this reads it from the store, into a copy: what the portal
// holds is not changed, and the copy is the caller's alone.
func (p *Portal) listed(d *Device) *Device {
	if d.Report == nil || !d.Report.Listless {
		return d
	}
	updates, seen, err := p.store.pendingOf(d.ID)
	if err != nil {
		logs.Logf("error", "A device's pending updates could not be read", "device", d.Name, "why", err.Error())
	}
	with, report := *d, *d.Report
	report.Updates, report.Listless = updates, false
	with.Report, with.Seen = &report, seen
	return &with
}

// listSumOf is a sum of a list by which the same list is known again.
func listSumOf(updates []Update) string {
	b, _ := json.Marshal(updates)
	sum := sumOf(b)
	return hex.EncodeToString(sum[:8])
}

// newList readies a report that is about to become a device's: its counts
// are made and its list is summed. A list that is the one the store
// already holds for the device is let go at once, so that nothing of it
// is written again. For any other, when the device's own list had been
// let go, when each update was first seen there is read back from the
// store, which the remembering of the new list goes by.
func (p *Portal) newList(d *Device, r *Report) {
	r.ListSum, r.Listless = listSumOf(r.Updates), false
	old := d.Report
	if old != nil && old.Listless && old.Sum != nil && old.ListSum == r.ListSum {
		r.Updates, r.Sum, r.Listless = nil, old.Sum, true
		return
	}
	r.Sum = pendingSumOf(r.Updates)
	if old != nil && old.Listless {
		was, seen, err := p.store.pendingOf(d.ID)
		if err != nil && p.failed == nil {
			// Nothing of this change is saved, as when a write fails.
			p.failed = err
		}
		d.Seen = seen
		// What was pending and is in the new list no more has left: it
		// is counted for the day, by how long it had waited.
		if err == nil {
			p.left(time.Now(), was, seen, r.Updates)
		}
	}
}

// unlist lets a device's list of pending updates go, with when each was
// first seen: it is in the store, and what the pages about many devices
// need of it is in the counts. The report is replaced by one without the
// list and never changed, because a reader may still hold the old one.
func unlist(d *Device) {
	if r := d.Report; r != nil && !r.Listless {
		c := *r
		if c.Sum == nil {
			c.Sum = pendingSumOf(c.Updates)
		}
		if c.ListSum == "" {
			c.ListSum = listSumOf(c.Updates)
		}
		c.Updates, c.Listless = nil, true
		d.Report = &c
	}
	d.Seen = nil
}

// youngOf is Device.young for a device as the portal holds it. A job that
// waits for nothing needs no list.
func (p *Portal) youngOf(d *Device, days int, now time.Time) []string {
	if days <= 0 {
		return nil
	}
	return p.listed(d).young(days, now)
}
