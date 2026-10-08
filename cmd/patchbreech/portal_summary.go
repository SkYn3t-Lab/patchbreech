// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import "time"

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
	// Installable is the unblocked updates that name the version they
	// bring, which is what can be installed, and InstallableSecurity the
	// security fixes among them: what a rule about pending updates asks.
	Installable, InstallableSecurity int
	// Kinds counts the unblocked updates by kind, and Takes the
	// installable ones by what installing them takes on this device.
	Kinds, Takes map[string]int
}

// pendingSumOf counts a list.
func pendingSumOf(updates []Update) *pendingSum {
	s := &pendingSum{Kinds: map[string]int{}, Takes: map[string]int{}}
	for i := range updates {
		u := &updates[i]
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
			s.Takes[impactOf(*u).Class()]++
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

// each is eachDevice for the portal's devices.
func (p *Portal) each(devices []Device, fn func(d *Device)) { eachAsHeld(devices, fn) }

// listed is the device with its list of pending updates, and when each
// was first seen, there to be read. Everything that reads the list of one
// device asks for the device here first.
func (p *Portal) listed(d *Device) *Device { return d }

// youngOf is Device.young for a device as the portal holds it. A job that
// waits for nothing needs no list.
func (p *Portal) youngOf(d *Device, days int, now time.Time) []string {
	if days <= 0 {
		return nil
	}
	return p.listed(d).young(days, now)
}
