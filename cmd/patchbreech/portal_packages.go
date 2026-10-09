// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import "strings"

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
func installedAs(u Update) (kind, name string, ok bool) {
	switch u.Provider {
	case "apt":
		// A package of another architecture is "name:arch"; the list of
		// what is installed has the name alone.
		name, _, _ = strings.Cut(u.Name, ":")
		return "apt", name, true
	case "dnf", "dnf5", "yum":
		name = u.Name
		if dot := strings.LastIndexByte(name, '.'); dot > 0 && has(rpmArches, name[dot+1:]) {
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
}

// pendingFor matches a device's pending updates to what it has installed,
// which is given as the kinds and names it has, each as softwareKey makes
// it: for each installed package that has an update, the update; and how
// many updates are for nothing in the list, whether because updates of
// that sort are not for a package or because no package of that name is
// there. Those are on the device's own page all the same.
func pendingFor(updates []Update, installed map[string]bool) (byPackage map[string]softwarePending, apart int) {
	byPackage = map[string]softwarePending{}
	for _, u := range updates {
		kind, name, ok := installedAs(u)
		key := softwareKey(kind, name)
		if !ok || u.Target == "" || !installed[key] {
			apart++
			continue
		}
		byPackage[key] = softwarePending{Item: u.Provider + "|" + u.Name, Target: u.Target, Security: u.Security, Blocked: u.Blocked}
	}
	return byPackage, apart
}

// softwareBehind is, for one installed package, the devices that have an
// update waiting for it that can be installed, and the names those updates
// go by when a job is made of them.
type softwareBehind struct {
	Devices int
	Items   []Item
}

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
		counted := map[string]bool{}
		for k := range d.pending() {
			u := &d.pending()[k]
			kind, name, ok := installedAs(*u)
			if !ok || u.Target == "" || u.Blocked != "" {
				continue
			}
			key := softwareKey(kind, name)
			b := out[key]
			if b == nil {
				b = &softwareBehind{}
				out[key] = b
			}
			if !counted[key] {
				counted[key] = true
				b.Devices++
			}
			if item := (Item{u.Provider, u.Name}); !hasItem(b.Items, item) {
				b.Items = append(b.Items, item)
			}
		}
	})
	return out
}

func hasItem(list []Item, item Item) bool {
	for _, have := range list {
		if have == item {
			return true
		}
	}
	return false
}

// behind is that count, which the database makes (portal_vulns_fixes.go),
// kept until a device changes.
func (p *Portal) behind() map[string]*softwareBehind {
	return p.keptBehind.ofStore(p, p.store.softwareBehind)
}

// softwareKey names an installed package by its kind and its name.
func softwareKey(kind, name string) string { return kind + "\x00" + name }
