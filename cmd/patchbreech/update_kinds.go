// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import "github.com/SkYn3t-Lab/patchbreech/internal/model"

// updateKind is one kind of update in the words of the portal's forms.
type updateKind struct{ Kind, Words string }

// updateKinds are all of them, in the order the forms have them. A test
// holds the list to what the agent knows (providers).
var updateKinds = []updateKind{
	{"container", "containers"},
	{"apt", "apt packages"},
	{"dnf", "dnf packages"},
	{"yum", "yum packages"},
	{"zypper", "zypper packages"},
	{"pacman", "pacman packages"},
	{"apk", "apk packages"},
	{"opkg", "opkg packages"},
	{"openwrt", "OpenWrt releases"},
	{"snap", "snaps"},
	{"flatpak", "flatpaks"},
	{"pkg", "FreeBSD packages (pkg)"},
	{"freebsd-update", "FreeBSD base system (freebsd-update)"},
	{"windows-update", "Windows Update"},
	{"winget", "Windows applications (winget)"},
	{wingetPeopleKind, "Windows applications installed for one person (winget)"},
	{storeKind, "programs of the Microsoft Store"},
	{"softwareupdate", "macOS (softwareupdate)"},
	{"brew", "Homebrew packages"},
	{releaseKind, "programs from their maker's release page"},
	{gitKind, "Git checkouts"},
	{selfKind, "patchbreech itself"},
	{model.FwupdKind, "firmware on Linux (fwupd)"},
	{model.DellKind, "firmware and drivers of Dell machines"},
	{model.InsideKind, "packages inside running containers, in place"},
}

// installedKinds are those a job can install: the ones it takes along
// unless others are ticked, or the ones that have to be ticked themselves.
func installedKinds(toBeNamed bool) (out []updateKind) {
	for _, k := range updateKinds {
		if !reportOnlyKinds[k.Kind] && model.OnlyWhenNamed[k.Kind] == toBeNamed {
			out = append(out, k)
		}
	}
	return out
}
