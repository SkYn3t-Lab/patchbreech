// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"slices"
	"strings"
	"sync"
)

// What the portal works out from every device's report and keeps until a
// device changes.
//
// The Patches and Vulnerabilities pages, their spreadsheets and their API
// answers are each one pass over every pending update of every device. With
// thousands of devices that is too much to do again for every request, and
// between two reports the answer is the same.
//
// Each of them is made from the devices and from nothing else: not from
// the time, not from the tags, not from who asks. Portal.reportsNow counts
// the changes to devices: saveDevice, which every change to a device goes
// through, moves it on, and so does everything being read back from the
// store. The one change that does not is a device asking for work
// (savePolled), which changes what it can do and when it last asked, and
// neither is in any of these. A kept answer is given out only while the
// count is what it was when the answer was made.
//
// What is given out is shared by every request until the next change, so
// nobody may change it.

// rollup is one such answer.
type rollup[T any] struct {
	mu  sync.Mutex
	has bool
	at  uint64
	val T
}

// of returns what build makes of every device, made again only when a
// device has changed since it was last made. It takes the portal's lock
// for a moment, to read the count and to copy the devices, and holds it
// for none of the work, so no agent's report waits for a page. Callers
// must not hold the lock.
func (k *rollup[T]) of(p *Portal, build func([]Device) T) T {
	k.mu.Lock()
	defer k.mu.Unlock()
	p.mu.Lock()
	at := p.reportsNow
	p.done()
	if k.has && k.at == at {
		return k.val
	}
	devices, at := p.devicesAt()
	k.val, k.at, k.has = build(devices), at, true
	return k.val
}

// ofStore is of for an answer that is read from the store and not made
// from the devices the portal holds. An answer that cannot be read, with
// the database away for one, is not kept: what was read last is given out
// again, and the reading is tried again at the next asking.
func (k *rollup[T]) ofStore(p *Portal, build func() (T, error)) T {
	k.mu.Lock()
	defer k.mu.Unlock()
	p.mu.Lock()
	at := p.reportsNow
	p.done()
	if k.has && k.at == at {
		return k.val
	}
	val, err := build()
	if err != nil {
		logf("error", "What is kept of the fleet's pending updates could not be read; what was read last is shown", "why", err.Error())
		return k.val
	}
	k.val, k.at, k.has = val, at, true
	return k.val
}

// patchSet is every update that is pending somewhere.
type patchSet struct {
	// Lines are the updates: security fixes first, then whatever is missing
	// from the most devices.
	Lines []*patchLine
	// Classes counts the lines by what installing takes.
	Classes map[string]int
	// on is the devices that need each line, for a set that was made from
	// devices held in memory. A set read from the store has none: its
	// devices are read when a page shows them (Portal.waiting).
	on map[*patchLine][]patchOn
}

// patchLine is one version of one update, and the devices that need it.
type patchLine struct {
	Provider, Name, Target string
	Security               bool
	// Impact is what installing it takes, and Fixes and Rated what its
	// publisher says of it, each from the first device found to need it.
	Impact Impact
	Class  string
	Fixes  []string
	Rated  string
	// Current is a version it would replace, and Recorded what its
	// publisher records about restarting: those of the first device found
	// to need it, and so the first an example.
	Current, Recorded string
	// Needed is how many devices need it.
	Needed int
}

type patchOn struct{ ID, Name string }

// patchesOf turns the devices' latest reports into the updates that are
// pending, each with the devices that need it. The devices come by name,
// so the first device found to need an update is the same every time.
func patchesOf(devices []Device) *patchSet { return patchesIn(devices, eachAsHeld) }

// patchesIn is patchesOf with the way to go through the devices.
func patchesIn(devices []Device, each eachDevice) *patchSet {
	set := &patchSet{Classes: map[string]int{}, on: map[*patchLine][]patchOn{}}
	found := map[pendingKey]*patchLine{}
	each(devices, func(d *Device) {
		if d.Revoked || d.Report == nil {
			return
		}
		for k := range d.pending() {
			u := &d.pending()[k]
			if u.Target == "" || u.Blocked != "" {
				continue
			}
			line := found[pendingKey{u.Provider, u.Name, u.Target}]
			if line == nil {
				imp := impactOf(*u)
				line = &patchLine{Provider: u.Provider, Name: u.Name, Target: u.Target, Security: u.Security, Impact: imp, Class: imp.Class(), Fixes: u.CVEs, Rated: u.Severity, Current: u.Current, Recorded: u.Restart}
				found[pendingKey{u.Provider, u.Name, u.Target}] = line
				set.Lines = append(set.Lines, line)
				set.Classes[line.Class]++
			}
			line.Needed++
			set.on[line] = append(set.on[line], patchOn{d.ID, d.Name})
		}
	})
	sortPatches(set.Lines)
	return set
}

// patchSetOf makes the same of what the store keeps of pending updates:
// one line for each, with how many devices need it and without them.
func patchSetOf(lines []pendingLine) *patchSet {
	set := &patchSet{Classes: map[string]int{}}
	for _, l := range lines {
		imp := impactOf(Update{Provider: l.Provider, Name: l.Name, Current: l.Installed, Target: l.Target, Security: l.Security, CVEs: l.CVEs, Severity: l.Severity, Restart: l.Restart})
		line := &patchLine{Provider: l.Provider, Name: l.Name, Target: l.Target, Security: l.Security, Impact: imp, Class: imp.Class(), Fixes: l.CVEs, Rated: l.Severity, Current: l.Installed, Recorded: l.Restart, Needed: l.Devices}
		set.Lines = append(set.Lines, line)
		set.Classes[line.Class]++
	}
	sortPatches(set.Lines)
	return set
}

// sortPatches puts security fixes first, then whatever is missing from
// the most devices. The order ends in what no two lines share, so that
// lines that tie come in the same order every time the page is made.
func sortPatches(lines []*patchLine) {
	slices.SortFunc(lines, func(a, b *patchLine) int {
		switch {
		case a.Security != b.Security:
			if a.Security {
				return -1
			}
			return 1
		case a.Needed != b.Needed:
			return b.Needed - a.Needed
		case a.Name != b.Name:
			return strings.Compare(a.Name, b.Name)
		case a.Target != b.Target:
			return strings.Compare(a.Target, b.Target)
		}
		return strings.Compare(a.Provider, b.Provider)
	})
}

// patches is every update that is pending somewhere, kept until a device
// changes. It is read from what the store keeps of them and not worked
// out from the devices' lists.
func (p *Portal) patches() *patchSet {
	set := p.keptPatches.ofStore(p, func() (*patchSet, error) {
		lines, err := p.store.pendingLines()
		if err != nil {
			return nil, err
		}
		return patchSetOf(lines), nil
	})
	if set == nil {
		return &patchSet{Classes: map[string]int{}}
	}
	return set
}

// waiting is the devices that need each of some lines of a set: at most
// that many for each, or all of them when most is nought. For a set made
// from devices in memory they are in the set; for one read from the store
// they are read now, and when that fails there are none and the log says
// why.
func (p *Portal) waiting(set *patchSet, lines []*patchLine, most int) map[*patchLine][]patchOn {
	out := map[*patchLine][]patchOn{}
	if set.on != nil {
		for _, line := range lines {
			on := set.on[line]
			if most > 0 && len(on) > most {
				on = on[:most]
			}
			out[line] = on
		}
		return out
	}
	keys := make([]pendingKey, len(lines))
	for i, line := range lines {
		keys[i] = pendingKey{line.Provider, line.Name, line.Target}
	}
	found, err := p.store.pendingWaiting(keys, most)
	if err != nil {
		logf("error", "The devices that wait for an update could not be read", "why", err.Error())
		return out
	}
	for i, line := range lines {
		out[line] = found[keys[i]]
	}
	return out
}

// vulnSet is what vulnsOf returns.
type vulnSet struct {
	Rows   []vuln
	Totals vulnTotals
}

// vulns is the vulnerabilities that pending updates fix, kept until a
// device changes.
func (p *Portal) vulns() ([]vuln, vulnTotals) {
	set := p.keptVulns.of(p, func(devices []Device) *vulnSet {
		rows, totals := vulnsIn(devices, p.each)
		return &vulnSet{rows, totals}
	})
	return set.Rows, set.Totals
}

// takesOf counts the pending updates of every device by what installing
// them takes.
func takesOf(devices []Device) map[string]int {
	takes := map[string]int{}
	for i := range devices {
		d := &devices[i]
		if d.Revoked || d.Report == nil {
			continue
		}
		for class, n := range d.Report.sum().Takes {
			takes[class] += n
		}
	}
	return takes
}

// takes is that count, kept until a device changes.
func (p *Portal) takes() map[string]int { return p.keptTakes.of(p, takesOf) }
