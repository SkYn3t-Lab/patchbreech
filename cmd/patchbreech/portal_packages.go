// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// Packages: what is installed, and what of it has an update waiting.
//
// A device reports two lists that are about the same things and are named
// by different programs: what is installed, from the package database, and
// what is pending, from whatever finds updates. To say of an installed
// package that an update is waiting for it, one has to be matched to the
// other, by the kind of package and its name, and each program names
// things its own way. The matching here is exact and is written down for
// each kind; where two names cannot be held to mean the same package, they
// are not matched, and the update stays listed as it always was, on the
// device's own page, so nothing is hidden by a match that was not made.

// rpmArches are the architectures dnf puts after a package's name, with a
// full stop between: "openssl-libs.x86_64". The package database names the
// package without it.
var rpmArches = []string{"x86_64", "noarch", "aarch64", "i686", "i386", "ppc64le", "s390x", "armv7hl", "riscv64", "src"}

// installedAs is the kind and the name under which the package an update
// is for stands in the list of what is installed, and whether updates of
// that sort are for an installed package at all. A container's image, a
// Windows update and an update of a base system are not.
func installedAs(u model.Update) (kind, name string, ok bool) {
	switch u.Provider {
	case "apt":
		// A package of another architecture is "name:arch"; the list of
		// what is installed has the name alone.
		name, _, _ = strings.Cut(u.Name, ":")
		return "apt", name, true
	case "dnf", "dnf5", "yum":
		name = u.Name
		if dot := strings.LastIndexByte(name, '.'); dot > 0 && model.Has(rpmArches, name[dot+1:]) {
			name = name[:dot]
		}
		return "rpm", name, true
	case "zypper":
		return "rpm", u.Name, true
	case "flatpak":
		// An ID installed in more than one branch is "ID//branch" or
		// "ID/arch/branch"; the list of what is installed has the ID alone.
		name, _, _ = strings.Cut(u.Name, "/")
		return "flatpak", name, true
	case "apk", "pacman", "opkg", "pkg", "snap":
		return u.Provider, u.Name, true
	}
	return "", "", false
}

// softwarePending is an update that waits for an installed package.
type softwarePending struct {
	// Item is how the update is named when it is chosen for a job.
	Item     string
	Target   string
	Security bool
	// Blocked is why it will not be applied by itself, if it will not.
	Blocked string
	// Name is the update's own name, which says which it is where a
	// package has more than one.
	Name string
}

// pendingFor matches a device's pending updates to what it has installed,
// which is given as the kinds and names it has, each as softwareKey makes
// it: for each installed package that has an update, its updates, in the
// order reported; and how many updates are for nothing in the list,
// whether because updates of that sort are not for a package or because
// no package of that name is there. Those are on the device's own page
// all the same. A package has more than one update where the list of what
// is installed has one name for several things that are updated apart:
// two branches of a flatpak, or an apt package of two architectures.
func pendingFor(updates []model.Update, installed map[string]bool) (byPackage map[string][]softwarePending, apart int) {
	byPackage = map[string][]softwarePending{}
	for _, u := range updates {
		kind, name, ok := installedAs(u)
		key := softwareKey(kind, name)
		if !ok || u.Target == "" || !installed[key] {
			apart++
			continue
		}
		byPackage[key] = append(byPackage[key], softwarePending{Item: u.Provider + "|" + u.Name, Target: u.Target, Security: u.Security, Blocked: u.Blocked, Name: u.Name})
	}
	return byPackage, apart
}

// softwareBehind is, for one installed package, the devices that have an
// update waiting for it that can be installed, and the names those updates
// go by when a job is made of them.
type softwareBehind struct {
	// Devices is how many devices wait for an update of the package, for a
	// package whose updates go by one name. For one whose updates go by
	// more it is nothing, and each name has its own count: a device may
	// wait for two of the names, and to count it once means reading every
	// device's list for those names, which at ten thousand devices took
	// seconds for a page of such packages and grows with the fleet. A
	// number is given only where it is exact and costs what a page costs.
	Devices int
	Items   []model.Item
	// On is how many devices each of the names waits on: what the Patches
	// page shows for that update, summed over the versions it is offered
	// at. A device holds an update of one name once (onceEach), so the
	// sum is the devices.
	On map[model.Item]int
}

// settle gives a package whose updates go by one name that name's count.
func (b *softwareBehind) settle() {
	b.Devices = 0
	if len(b.Items) == 1 {
		b.Devices = b.On[b.Items[0]]
	}
}

// behindPart is one of the names the updates of a package go by, and the
// devices it waits on.
type behindPart struct {
	model.Item
	Devices int
}

// Parts are the names by themselves, for a package whose updates go by
// more than one, so that one of them can be installed without the others:
// one branch of a flatpak installed in two. A package with one name has
// none, because the package's own count and button are that name's.
//
// No more than severalShown are given, the first by kind and name: a row
// of the page stays a few lines however many branches a fleet has of one
// ID, and PartsMore says how many are left to the Patches page.
func (b *softwareBehind) Parts() []behindPart {
	if len(b.Items) < 2 {
		return nil
	}
	var parts []behindPart
	for _, item := range b.Items[:min(len(b.Items), severalShown)] {
		parts = append(parts, behindPart{item, b.On[item]})
	}
	return parts
}

// PartsMore is how many names Parts leaves out.
func (b *softwareBehind) PartsMore() int { return max(len(b.Items)-severalShown, 0) }

// severalShown is how many updates of one package a row of the Software
// pages names one by one, on a device's list and on the fleet's: as many
// as it names versions, so that the two cells of a row stop alike.
const severalShown = softwareVersionsShown

// behindOf counts, for every installed package any device has an update
// waiting for, the devices that can install one, with the names the
// updates go by. An update that is held back, or that a device cannot be
// given, is not counted: this is what a job would install.
func behindOf(devices []Device) map[string]*softwareBehind { return behindIn(devices, eachAsHeld) }

// behindIn is behindOf with the way to go through the devices.
func behindIn(devices []Device, each eachDevice) map[string]*softwareBehind {
	out := map[string]*softwareBehind{}
	each(devices, func(d *Device) {
		if d.Revoked || d.Report == nil {
			return
		}
		for k := range d.pending() {
			u := &d.pending()[k]
			kind, name, ok := installedAs(*u)
			if !ok || u.Target == "" || u.Blocked != "" {
				continue
			}
			key := softwareKey(kind, name)
			b := out[key]
			if b == nil {
				b = &softwareBehind{On: map[model.Item]int{}}
				out[key] = b
			}
			item := model.Item{Provider: u.Provider, Name: u.Name}
			if !hasItem(b.Items, item) {
				b.Items = append(b.Items, item)
			}
			// A device holds an update of one name once (onceEach), so
			// this is one for each device.
			b.On[item]++
		}
	})
	for _, b := range out {
		b.settle()
	}
	return out
}

// onceEach is a report's pending updates with each update, by its kind and
// name, kept once. Every count of the devices an update waits on, here and
// on the Patches page, takes a device to hold an update once: the database
// keeps a count for each version of an update, and the devices of a name
// are the sum of them. A report that names one twice would make one device
// two.
//
// The one kept is the one a package manager would install: the higher
// version by the ordering of that kind of package, where the program has
// it and it can tell, and otherwise the one listed last. It stands where
// the first stood. What was left out is said in one line of the log.
//
// Two Windows updates of one title are not one update named twice when
// their article numbers or identities differ, which is what the target of
// a Windows update holds: those are both kept, each under a name that says
// which it is. An agent that knows this names them so itself; this is for
// the report of one that does not.
func onceEach(device string, updates []model.Update) []model.Update {
	marks := make([]string, len(updates))
	for i, u := range updates {
		marks[i] = u.Target
	}
	winApart(updates, marks)
	at := make(map[model.Item]int, len(updates))
	out := updates[:0:0]
	var twice []string
	for _, u := range updates {
		item := model.Item{Provider: u.Provider, Name: u.Name}
		i, seen := at[item]
		if !seen {
			at[item] = len(out)
			out = append(out, u)
			continue
		}
		if len(twice) < 5 && !model.Has(twice, u.Provider+" "+u.Name) {
			twice = append(twice, u.Provider+" "+u.Name)
		}
		if order := versionOrder[u.Provider]; order != nil {
			if cmp, ok := order(u.Target, out[i].Target); ok && cmp < 0 {
				continue
			}
		}
		out[i] = u
	}
	if len(out) == len(updates) {
		// Nothing was named twice: the list itself, as it came, and not a
		// copy that could differ from it in being empty or nothing.
		return updates
	}
	logs.Logf("warn", "A report named an update more than once; each is kept once, at its highest version or as listed last", "device", device, "left out", len(updates)-len(out), "updates", strings.Join(twice, ", "))
	return out
}

// versionOrder is how the versions of each kind of update compare, for the
// kinds the program can order.
var versionOrder = map[string]func(a, b string) (int, bool){
	"apt": support.DebCompare, "dnf": support.RpmCompare, "dnf5": support.RpmCompare, "yum": support.RpmCompare, "zypper": support.RpmCompare,
	"apk": support.ApkCompare, "pacman": pacmanCompare,
}

func hasItem(list []model.Item, item model.Item) bool {
	for _, have := range list {
		if have == item {
			return true
		}
	}
	return false
}

// softwareName is one installed package as a page names it.
type softwareName struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// behindOn is that count for the packages a page is about to show and no
// others, which the database makes (portal_vulns_fixes.go), and whether it
// could be made. It is asked for at every view and kept nowhere: a count
// for the whole fleet cost a reading of every pending update and was
// thrown away whenever a device reported, which in a large fleet is all
// the time.
func (p *Portal) behindOn(rows []softwareRow) (map[string]*softwareBehind, bool) {
	names := make([]softwareName, 0, len(rows))
	for _, row := range rows {
		names = append(names, softwareName{row.Kind, row.Name})
	}
	behind, err := p.store.softwareBehind(names)
	if err != nil {
		logs.Logf("error", "The devices each package's update waits on could not be read; the Software page is shown without them", "why", err.Error())
		return nil, false
	}
	return behind, true
}

// softwareKey names an installed package by its kind and its name.
func softwareKey(kind, name string) string { return kind + "\x00" + name }
