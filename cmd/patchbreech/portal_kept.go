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

// patchSet is every update that is pending somewhere.
type patchSet struct {
	// Lines are the updates: security fixes first, then whatever is missing
	// from the most devices.
	Lines []*patchLine
	// Devices are the devices the lines point at.
	Devices []patchOn
	// Classes counts the lines by what installing takes.
	Classes map[string]int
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
	// On are the devices that need it, as places in patchSet.Devices.
	On []int32
}

type patchOn struct{ ID, Name string }

// patchesOf turns the devices' latest reports into the updates that are
// pending, each with the devices that need it. The devices come by name,
// so the first device found to need an update is the same every time.
func patchesOf(devices []Device) *patchSet {
	set := &patchSet{Classes: map[string]int{}}
	type key struct{ provider, name, target string }
	found := map[key]*patchLine{}
	for i := range devices {
		d := &devices[i]
		if d.Revoked || d.Report == nil {
			continue
		}
		at := int32(-1)
		for k := range d.Report.Updates {
			u := &d.Report.Updates[k]
			if u.Target == "" || u.Blocked != "" {
				continue
			}
			line := found[key{u.Provider, u.Name, u.Target}]
			if line == nil {
				imp := impactOf(*u)
				line = &patchLine{Provider: u.Provider, Name: u.Name, Target: u.Target, Security: u.Security, Impact: imp, Class: imp.Class(), Fixes: u.CVEs, Rated: u.Severity}
				found[key{u.Provider, u.Name, u.Target}] = line
				set.Lines = append(set.Lines, line)
				set.Classes[line.Class]++
			}
			if at < 0 {
				at = int32(len(set.Devices))
				set.Devices = append(set.Devices, patchOn{d.ID, d.Name})
			}
			line.On = append(line.On, at)
		}
	}
	// The order ends in what no two lines share, so that lines that tie
	// come in the same order every time the page is made.
	slices.SortFunc(set.Lines, func(a, b *patchLine) int {
		switch {
		case a.Security != b.Security:
			if a.Security {
				return -1
			}
			return 1
		case len(a.On) != len(b.On):
			return len(b.On) - len(a.On)
		case a.Name != b.Name:
			return strings.Compare(a.Name, b.Name)
		case a.Target != b.Target:
			return strings.Compare(a.Target, b.Target)
		}
		return strings.Compare(a.Provider, b.Provider)
	})
	return set
}

// patches is every update that is pending somewhere, kept until a device
// changes.
func (p *Portal) patches() *patchSet { return p.keptPatches.of(p, patchesOf) }

// vulnSet is what vulnsOf returns.
type vulnSet struct {
	Rows   []vuln
	Totals vulnTotals
}

// vulns is the vulnerabilities that pending updates fix, kept until a
// device changes.
func (p *Portal) vulns() ([]vuln, vulnTotals) {
	set := p.keptVulns.of(p, func(devices []Device) *vulnSet {
		rows, totals := vulnsOf(devices)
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
		for k := range d.Report.Updates {
			if u := &d.Report.Updates[k]; u.Target != "" && u.Blocked == "" {
				takes[impactOf(*u).Class()]++
			}
		}
	}
	return takes
}

// takes is that count, kept until a device changes.
func (p *Portal) takes() map[string]int { return p.keptTakes.of(p, takesOf) }
