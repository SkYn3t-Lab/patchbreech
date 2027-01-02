// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"slices"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// UpdateKind is one kind of update in the words of the portal's forms.
type UpdateKind struct{ Kind, Words string }

// UpdateKinds are all of them, in the order the forms have them. A test
// holds the list to what the agent knows (providers).
var UpdateKinds = []UpdateKind{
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
	{"pkg", "FreeBSD and DragonFly BSD packages (pkg)"},
	{"freebsd-update", "FreeBSD base system (freebsd-update)"},
	{openbsdPkgKind, "OpenBSD packages (pkg_add)"},
	{syspatchKind, "OpenBSD base system (syspatch)"},
	{openbsdReleaseKind, "the next release of OpenBSD (reported, not installed)"},
	{pkginKind, "NetBSD packages (pkgin)"},
	{xbpsKind, "Void Linux packages (xbps)"},
	{portageKind, "Gentoo packages (portage)"},
	{slackpkgKind, "Slackware packages (slackpkg)"},
	{opnsenseKind, "OPNsense firmware updates"},
	{opnsenseReleaseKind, "the next release series of OPNsense (reported, not installed)"},
	{pfsenseKind, "pfSense upgrades"},
	{truenasKind, "TrueNAS updates"},
	{nixosKind, "NixOS built from channels"},
	{nixosFlakeKind, "NixOS built from a flake (reported, not installed)"},
	{guixSystemKind, "Guix System"},
	{ipsKind, "illumos and Solaris packages (IPS pkg)"},
	{"windows-update", "Windows Update"},
	{model.WindowsDriverKind, "drivers from Windows Update"},
	{model.WindowsOptionalKind, "optional updates from Windows Update"},
	{"winget", "Windows applications (winget)"},
	{wingetPeopleKind, "Windows applications installed for one person (winget)"},
	{StoreKind, "programs of the Microsoft Store"},
	{chocoKind, "Chocolatey packages"},
	{scoopKind, "Scoop apps"},
	{"pipx", "pipx programs"},
	{"uv", "uv tools"},
	{"npm", "npm global packages"},
	{"cargo", "programs installed with cargo"},
	{"go", "programs installed with go install"},
	{"gem", "Ruby gems installed for one person"},
	{"rustup", "Rust toolchains (rustup)"},
	{"pip", "Python packages installed with pip"},
	{officeKind, "Microsoft Office (Click-to-Run)"},
	{appImageKind, "AppImages"},
	{"nix", "Nix profiles"},
	{"guix", "Guix profiles"},
	{lockfileKind, "libraries in the lockfiles of projects"},
	{editorKind, "extensions of Visual Studio Code and its open builds"},
	{"clamav-signatures", "ClamAV virus signatures"},
	{"suricata-rules", "Suricata detection rules"},
	{"pihole-blocklists", "Pi-hole blocklists"},
	{"softwareupdate", "macOS (softwareupdate)"},
	{"brew", "Homebrew packages"},
	{ReleaseKind, "programs from their maker's release page"},
	{GitKind, "Git checkouts"},
	{SelfKind, "patchbreech itself"},
	{model.FwupdKind, "firmware on Linux (fwupd)"},
	{model.DellKind, "firmware and drivers of Dell machines"},
	{model.HPKind, "firmware and drivers of HP machines"},
	{model.LenovoKind, "firmware and drivers of Lenovo machines"},
	{ApplianceKind, "releases of network devices, storage servers, hypervisors, phones, tablets and Chromebooks"},
}

// GoneKinds are those a job or policy names that there are no longer. A form
// keeps them, because one saved without any kind is for every kind.
func GoneKinds(named []string) (gone []string) {
	for _, name := range named {
		if !slices.ContainsFunc(UpdateKinds, func(k UpdateKind) bool { return k.Kind == name }) {
			gone = append(gone, name)
		}
	}
	return gone
}

// InstalledKinds are those a job can install: the ones it takes along
// unless others are ticked, or the ones that have to be ticked themselves.
func InstalledKinds(toBeNamed bool) (out []UpdateKind) {
	for _, k := range UpdateKinds {
		if !ReportOnlyKinds[k.Kind] && model.OnlyWhenNamed[k.Kind] == toBeNamed {
			out = append(out, k)
		}
	}
	return out
}
