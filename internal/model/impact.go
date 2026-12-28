// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package model

import (
	"path"
	"strings"
	"sync"
)

// What installing an update takes.
//
// Every pending update is put in one of four classes: it needs nothing; it
// needs the machine restarted to take effect; it may need a person, because
// it is the kind of update that can leave a machine or a service broken or
// out of reach; or both. The class comes from a short list of stated rules
// about what the update is, never from a guess about how it will go, and
// each one says why. A rule can be wrong about a particular machine: the
// class is there to plan by, to decide what may go in unattended and what
// somebody should be present for.
//
// The portal and the agent work the class out from the same rules, the
// portal to show and filter by it, the agent to carry out a job that asks
// for only some classes.

// Impact is what installing one update takes, and why.
type Impact struct {
	Restart bool
	Hands   bool
	Why     []string
}

// The four classes, as they are stored, filtered by and shown.
const (
	ImpactRoutine      = "routine"
	ImpactRestart      = "restart"
	ImpactHands        = "hands"
	ImpactRestartHands = "restart-hands"
)

var ImpactClasses = []string{ImpactRoutine, ImpactRestart, ImpactHands, ImpactRestartHands}

// Class is which of the four it is.
func (i Impact) Class() string {
	switch {
	case i.Restart && i.Hands:
		return ImpactRestartHands
	case i.Hands:
		return ImpactHands
	case i.Restart:
		return ImpactRestart
	}
	return ImpactRoutine
}

// Label is the class in a few words.
func (i Impact) Label() string { return ImpactLabel(i.Class()) }

func ImpactLabel(class string) string {
	switch class {
	case ImpactRestartHands:
		return "restart, may need hands"
	case ImpactHands:
		return "may need hands"
	case ImpactRestart:
		return "restart"
	}
	return "routine"
}

// Reason is why, as one sentence.
func (i Impact) Reason() string {
	if len(i.Why) == 0 {
		return "No rule says this needs a restart or a person."
	}
	return strings.Join(i.Why, " ")
}

// An impactRule says that updates of some kinds whose names match some
// patterns need a restart, may need a person, or both, and why. Patterns
// are matched against the name in lower case, the way a shell matches file
// names. No kinds means every kind.
type impactRule struct {
	Kinds    []string
	Names    []string
	Restart  bool
	Hands    bool
	Why      string
	contains bool // the patterns are words to find anywhere in the name
}

var packageKinds = []string{"apt", "dnf", "yum", "zypper", "pacman", "apk", "opkg", "pkg", "openbsd-pkg", "pkgin", "xbps", "portage", "slackpkg"}

var impactRules = []impactRule{
	// Restart: what a running machine keeps using in its old form until it starts again.
	{Kinds: packageKinds, Restart: true, Why: "A new kernel is used only after a restart.",
		Names: []string{"linux-image*", "linux-generic*", "linux-virtual*", "linux-modules*", "linux", "linux-lts", "linux-zen", "linux-hardened", "linux-virt", "kernel", "kernel-core*", "kernel-default*", "kernel-modules*", "kernel-uek*", "kmod-*", "freebsd-kernel*", "linux-raspi*"}},
	{Kinds: packageKinds, Restart: true, Why: "Processor microcode and firmware are loaded when the machine starts.",
		Names: []string{"*-microcode", "*-ucode", "microcode_ctl", "linux-firmware*", "ucode-*", "kernel-firmware*"}},
	{Kinds: packageKinds, Restart: true, Why: "Every running program keeps the old C library until it is restarted, which in practice means the machine.",
		Names: []string{"libc6", "libc-bin", "glibc", "glibc-common", "musl", "libc", "freebsd-clibs*"}},
	{Kinds: packageKinds, Restart: true, Why: "The init system and the message bus cannot be replaced under a running machine.",
		Names: []string{"systemd", "systemd-sysv", "libsystemd0", "dbus", "dbus-daemon", "dbus-broker", "openrc", "busybox", "freebsd-runtime*", "freebsd-rc*"}},
	{Kinds: []string{"freebsd-update"}, Restart: true, Why: "A base-system update replaces the kernel and the programs the machine runs on."},

	{Kinds: []string{"syspatch"}, Restart: true, Why: "A patch to the kernel is used only after a restart."},

	{Kinds: []string{"opnsense", "pfsense", "truenas"}, Restart: true, Hands: true, Why: "The whole system of a firewall or storage server is updated: everything that depends on it is cut off while it restarts."},
	{Kinds: []string{"ips"}, Restart: true, Why: "The update is made in a new boot environment, which is used after a restart."},

	// Hands: what can leave the machine unable to start, or out of reach.
	{Kinds: packageKinds, Hands: true, Why: "This is part of how the machine starts; if it goes wrong the machine may not come back up.",
		Names: []string{"grub*", "shim*", "systemd-boot*", "dracut*", "initramfs-tools*", "mkinitcpio*", "efibootmgr", "u-boot*", "syslinux*", "zfs*", "cryptsetup*", "lvm2*", "mdadm*"}},
	{Kinds: packageKinds, Hands: true, Why: "This is part of how the machine is reached over the network; if it goes wrong you may be cut off from it.",
		Names: []string{"openssh-server", "openssh", "dropbear*", "networkmanager", "network-manager", "netplan.io", "systemd-networkd", "netifd", "ifupdown*", "wireguard*", "ufw", "firewalld", "nftables", "iptables*", "firewall4", "dnsmasq*"}},
	{Kinds: packageKinds, Hands: true, Why: "A database keeps its data in a form that can change between versions: read its upgrade notes and have a backup.",
		Names: []string{"postgresql*", "mysql-server*", "mysql-community-server*", "mariadb-server*", "mariadb", "mongodb*", "mongod*", "redis", "redis-server", "valkey*", "elasticsearch*", "opensearch*", "influxdb*", "clickhouse-server*", "slapd", "389-ds*"}},
	{Kinds: packageKinds, Hands: true, Why: "Updating the container engine restarts every container on the machine.",
		Names: []string{"docker-ce", "docker.io", "docker", "moby-engine", "containerd*", "runc", "podman", "cri-o", "kubelet", "k3s*"}},
	{Kinds: packageKinds, Hands: true, Why: "Other machines may depend on this hypervisor or storage service while it is updated.",
		Names: []string{"qemu-kvm*", "qemu-system*", "libvirt-daemon*", "pve-*", "proxmox-ve", "xen-hypervisor*", "nfs-kernel-server", "samba", "ceph*", "glusterfs-server*"}},

	{Kinds: []string{"openwrt"}, contains: true, Restart: true, Hands: true, Why: "A new image is written over the whole system of the device: everything behind it is offline for some minutes, and one that does not come back needs somebody beside it.",
		Names: []string{""}},
	{Kinds: []string{FwupdKind, DellKind, HPKind, LenovoKind}, contains: true, Restart: true, Hands: true, Why: "Firmware is written into the hardware: a bad one can stop the machine starting or a device working, and there is seldom a way back.",
		Names: []string{""}},

	// Windows.
	{Kinds: WindowsUpdateKinds, contains: true, Restart: true, Hands: true, Why: "A feature update installs a new version of Windows: it takes a long time, restarts more than once and can fail part way.",
		Names: []string{"feature update", "upgrade to windows"}},
	{Kinds: WindowsUpdateKinds, contains: true, Restart: true, Hands: true, Why: "Firmware and drivers come from the hardware's maker and a bad one can stop the machine starting or a device working.",
		Names: []string{"firmware", "bios", "driver"}},
	{Kinds: WindowsUpdateKinds, contains: true, Restart: true, Why: "Cumulative, security and servicing updates of Windows finish at a restart.",
		Names: []string{"cumulative update", "security update", "servicing stack", "quality rollup", ".net framework", "update for windows", "update for microsoft windows"}},
}

// ImpactOf works out what installing an update takes.
func ImpactOf(u Update) Impact {
	name := packageName(u)
	// Windows Update's own record of an update, where a scan reported it,
	// is part of what the rules go by. Nothing else has one.
	recorded := ""
	if IsWindowsUpdate(u.Provider) {
		recorded = u.Restart
	}
	out := ruledImpact(u.Provider, name, recorded)
	// Whatever it is, a jump to a new major version is the kind of update
	// that changes how a thing behaves.
	if from, to := majorOf(u.Current), majorOf(u.Target); from != "" && to != "" && from != to && u.Provider != "container" && u.Provider != InsideKind && u.Provider != "flatpak" && u.Provider != "snap" {
		out.Hands = true
		// A list of its own: the reasons the rules gave are shared with
		// every other update of that name.
		out.Why = append(out.Why[:len(out.Why):len(out.Why)], "It moves to a new major version, "+from+" to "+to+", which can change how it behaves or what it needs.")
	}
	if u.Provider == "pacman" {
		out.Restart = out.Restart || strings.HasPrefix(name, "linux")
	}
	return out
}

// ruledImpact is what the table of rules says about updates of one kind
// with one name and, for Windows Update, one record of how the update
// behaves about a restart. Going through the table costs a few hundred
// pattern matches, and a portal asks about every pending update of every
// device again and again, so each answer is kept. It depends on nothing
// but those three and the table, which is fixed, so a kept answer is never
// out of date. The names come from other machines, so how many are kept is
// bounded: past that everything is forgotten and worked out again.
func ruledImpact(kind, name, recorded string) Impact {
	key := impactKey{kind, name, recorded}
	impactKept.RLock()
	out, ok := impactKept.m[key]
	impactKept.RUnlock()
	if ok {
		return out
	}
	out = ruledImpactFresh(kind, name, recorded)
	impactKept.Lock()
	if len(impactKept.m) >= impactKeptMost {
		impactKept.m = map[impactKey]Impact{}
	}
	impactKept.m[key] = out
	impactKept.Unlock()
	return out
}

type impactKey struct{ kind, name, recorded string }

const impactKeptMost = 100000

var impactKept = struct {
	sync.RWMutex
	m map[impactKey]Impact
}{m: map[impactKey]Impact{}}

// ruledImpactFresh goes through the table. Nobody may change the list of
// reasons it returns.
func ruledImpactFresh(kind, name, restart string) Impact {
	var out Impact
	add := func(why string) {
		if !Has(out.Why, why) {
			out.Why = append(out.Why, why)
		}
	}
	// Windows Update keeps a record of every update that says how it behaves
	// about a restart. Where a scan reported it, the record decides and the
	// update's title is not asked.
	recorded := false
	if IsWindowsUpdate(kind) {
		recorded = true
		switch restart {
		case "never":
			add("Windows Update's own record of this update says it never needs a restart.")
		case "may":
			out.Restart = true
			add("Windows Update's own record of this update says it can ask for a restart.")
		case "always":
			out.Restart = true
			add("Windows Update's own record of this update says it always needs a restart.")
		case "pending":
			out.Restart = true
			add("Windows Update says this update is installed and waits for a restart to finish.")
		default:
			recorded = false
		}
	}
	titled := false
	for _, r := range impactRules {
		if len(r.Kinds) > 0 && !Has(r.Kinds, kind) {
			continue
		}
		if recorded && !r.Hands {
			continue // a rule that only reads a restart from the title
		}
		hit := len(r.Names) == 0
		for _, p := range r.Names {
			if r.contains {
				hit = hit || strings.Contains(name, p)
			} else if ok, _ := path.Match(p, name); ok {
				hit = true
			}
		}
		if hit {
			out.Restart, out.Hands = out.Restart || r.Restart && !recorded, out.Hands || r.Hands
			add(r.Why)
			titled = titled || r.Restart && !recorded && IsWindowsUpdate(kind)
		}
	}
	if titled {
		add("That it needs a restart is read from its title: Windows Update's own record of it was not reported.")
	}
	return out
}

// packageName is an update's name as the rules know it: lower case, and for
// a package without the architecture that dnf writes after a dot and apt
// after a colon.
func packageName(u Update) string {
	name := strings.ToLower(u.Name)
	if !Has(packageKinds, u.Provider) {
		return name
	}
	name, _, _ = strings.Cut(name, ":")
	if i := strings.LastIndex(name, "."); i > 0 {
		switch name[i+1:] {
		case "x86_64", "noarch", "aarch64", "i686", "i386", "armv7hl", "s390x", "ppc64le", "riscv64", "src":
			name = name[:i]
		}
	}
	return name
}

func Has(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// majorOf returns the first number of a version, such as "15" from
// "2:15.4-1ubuntu2", or nothing when the version does not start with one.
// A date used as a version, such as 20240203, is not a major version.
func majorOf(v string) string {
	v = strings.TrimSpace(v)
	if _, rest, ok := strings.Cut(v, ":"); ok && !strings.ContainsAny(v[:len(v)-len(rest)-1], ".-") {
		v = rest // an epoch, as in 2:1.4
	}
	v = strings.TrimPrefix(strings.ToLower(v), "v")
	end := 0
	for end < len(v) && v[end] >= '0' && v[end] <= '9' {
		end++
	}
	// Four digits starting 19 or 20 are a year: time-zone data and the like
	// are versioned by date, and a new year is not a new major version.
	if end == 0 || end > 4 || end == 4 && (v[:2] == "19" || v[:2] == "20") {
		return ""
	}
	if major := strings.TrimLeft(v[:end], "0"); major != "" {
		return major
	}
	return "0"
}

// allowed says whether an update of this class passes a job's "only"
// setting. An "only" this version does not know passes nothing.
func ImpactAllowed(only string, i Impact) bool {
	switch only {
	case "":
		return true
	case "routine":
		return !i.Restart && !i.Hands
	case "no-hands":
		return !i.Hands
	}
	return false
}
