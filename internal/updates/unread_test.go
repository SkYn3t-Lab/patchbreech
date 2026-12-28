// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"strings"
	"testing"
)

// Each reader of a list knows the lines its program prints that are not
// rows, so a list as that program prints it has nothing counted as not
// read: a note on every scan would teach people to pass it by. The lists
// here are the ones the tests of each reader already hold.
func TestListsAsPrintedHaveNothingUnread(t *testing.T) {
	if found, odd := readApk("WARNING: opening from cache\n" +
		"apk-tools-2.14.4-r1 x86_64 {apk-tools} (GPL-2.0-only) [upgradable from: apk-tools-2.14.4-r0]\n" +
		"libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]\n" +
		"zlib-1.3.2-r0 x86_64 {zlib} (Zlib) [installed]\n"); len(found) != 2 || odd.n != 0 {
		t.Errorf("apk: %d updates, %d lines not read: %q", len(found), odd.n, odd.first)
	}
	// The parts of OpenWrt's web interface, as OpenWrt 25.12.0 printed them.
	luci := "luci-26.358.38238~4f54d58 noarch {feeds/luci/collections/luci} (Apache-2.0) [upgradable from: luci-26.061.65855~27a9c0c]\n" +
		"luci-app-firewall-26.358.38238~4f54d58 noarch {feeds/luci/applications/luci-app-firewall} (Apache-2.0) [upgradable from: luci-app-firewall-26.061.65855~27a9c0c]\n"
	if found, odd := readApk(luci); len(found) != 2 || odd.n != 0 || found[1].Name != "luci-app-firewall" ||
		found[1].Current != "26.061.65855~27a9c0c" || found[1].Target != "26.358.38238~4f54d58" {
		t.Errorf("apk on OpenWrt: %+v, %d lines not read", found, odd.n)
	}
	if m := apkInstalled.FindStringSubmatch(luci); m == nil || m[1] != "luci" || m[2] != "26.358.38238~4f54d58" {
		t.Errorf("installed on OpenWrt: %q", m)
	}
	if got := apkOrigins(luci); got["luci-app-firewall"] != "feeds/luci/applications/luci-app-firewall" {
		t.Errorf("where OpenWrt's packages come from: %v", got)
	}
	if found, odd := readPacman("acl 2.3.2-1 -> 2.4.0-1\nlinux 6.12.1-1 -> 6.17.2-1 [ignored]\n"); len(found) != 2 || odd.n != 0 {
		t.Errorf("pacman: %d updates, %d lines not read: %q", len(found), odd.n, odd.first)
	}
	if found, odd := readPacman("warning: database file for 'extra' does not exist (use '-Sy' to download)\n:: Synchronizing package databases...\n"); len(found) != 0 || odd.n != 0 {
		t.Errorf("pacman's own lines: %d updates, %d lines not read: %q", len(found), odd.n, odd.first)
	}
	if found, odd := readOpkg("luci-base - 24.10.1 - 24.10.2\nlibustream - 2024.07.28 - 2025.01.04\n\n"); len(found) != 2 || odd.n != 0 {
		t.Errorf("opkg: %d updates, %d lines not read: %q", len(found), odd.n, odd.first)
	}
	if found, odd := readColumn("Name           Version                         Rev  Size   Publisher    Notes\n"+
		"gnome-46-2404  0+git.b31ceab-sdk0+git.f80dd8b  168  645MB  canonical**  -\n", "Version"); len(found) != 1 || odd.n != 0 {
		t.Errorf("snap: %d updates, %d lines not read: %q", len(found), odd.n, odd.first)
	}
	if found, odd := readColumn("All snaps up to date.\n", "Version"); len(found) != 0 || odd.n != 0 {
		t.Errorf("snap with nothing pending: %d updates, %d lines not read: %q", len(found), odd.n, odd.first)
	}
	if refs, _, odd := readFlatpakRows("Looking for updates…\n" +
		"org.gtk.Gtk3theme.Materia\tx86_64\t3.22\t\t7a4e720ca105\n" +
		"org.example.App\tx86_64\tstable\t2.1.0\t0123456789ab\n"); len(refs) != 2 || odd.n != 0 {
		t.Errorf("flatpak: %d rows, %d lines not read: %q", len(refs), odd.n, odd.first)
	}
	if found, odd := readAptSimulation("Reading package lists...\n" +
		"Building dependency tree...\n" +
		"The following packages have been kept back:\n  linux-image-generic\n" +
		"The following packages will be upgraded:\n  libssl3 google-chrome-stable\n" +
		"2 upgraded, 1 newly installed, 0 to remove and 1 not upgraded.\n" +
		"Inst libssl3 [3.0.13-0ubuntu3.5] (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-security [amd64])\n" +
		"Inst google-chrome-stable [154.0-1] (155.0-1 Google:1.0/stable [amd64])\n" +
		"Inst linux-modules-6.8.0-50 (6.8.0-50.51 Ubuntu:24.04/noble-updates [amd64])\n" +
		"Conf libssl3 (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-security [amd64])\n"); len(found) != 2 || odd.n != 0 {
		t.Errorf("apt: %d updates, %d lines not read: %q", len(found), odd.n, odd.first)
	}
}

// A line that is not a row, and not one the reader knows, is counted, and
// every row after it is still read.
func TestListsWithALineThatIsNotARow(t *testing.T) {
	strange := "Something nobody expected in the middle of the list"
	has := func(kind string, n int, odd unread) {
		t.Helper()
		if n != 2 || odd.n != 1 || len(odd.first) != 1 || odd.first[0] != strange {
			t.Errorf("%s: %d rows read of 2, %d lines not read: %q", kind, n, odd.n, odd.first)
		}
	}
	apk, odd := readApk("apk-tools-2.14.4-r1 x86_64 {apk-tools} (GPL-2.0-only) [upgradable from: apk-tools-2.14.4-r0]\n" + strange + "\n" +
		"libssl3-3.3.7-r0 x86_64 {openssl} (Apache-2.0) [upgradable from: libssl3-3.3.0-r2]\n")
	has("apk", len(apk), odd)
	pacman, odd := readPacman("acl 2.3.2-1 -> 2.4.0-1\n" + strange + "\nzlib 1.3-1 -> 1.3.1-1\n")
	has("pacman", len(pacman), odd)
	opkg, odd := readOpkg("luci-base - 24.10.1 - 24.10.2\n" + strange + "\nlibustream - 2024.07.28 - 2025.01.04\n")
	has("opkg", len(opkg), odd)
	refs, _, odd := readFlatpakRows("org.example.App\tx86_64\tstable\t2.1.0\t0123456789ab\n" + strange + "\norg.example.Other\tx86_64\tstable\t1.0\tba9876543210\n")
	has("flatpak", len(refs), odd)

	// snap: a row with too few words to reach the heading was dropped
	// without a word.
	snap, odd := readColumn("Name   Version  Rev  Size   Publisher    Notes\ncore22 20260101 168  77MB   canonical**  base\nshort\nlxd    6.5      999  110MB  canonical**  -\n", "Version")
	if len(snap) != 2 || odd.n != 1 || odd.first[0] != "short" {
		t.Errorf("snap: %d rows read of 2, %d lines not read: %q", len(snap), odd.n, odd.first)
	}
	// And a table whose heading is not the one looked for is all unread.
	if snap, odd := readColumn("Name   Edition  Rev\ncore22 20260101 168\n", "Version"); len(snap) != 0 || odd.n != 2 {
		t.Errorf("snap with another heading: %d rows, %d lines not read", len(snap), odd.n)
	}

	// apt: the rows are the lines that begin "Inst"; one that is in neither
	// shape a row has is counted, and no other line of apt's account is.
	apt, odd := readAptSimulation("Inst libssl3 [3.0.13-0ubuntu3.5] (3.0.13-0ubuntu3.6 Ubuntu:24.04/noble-security [amd64])\n" +
		strange + "\nInst something printed another way\n" +
		"Inst curl [8.5.0-2] (8.5.0-3 Ubuntu:24.04/noble-updates [amd64])\n")
	if len(apt) != 2 || odd.n != 1 || !strings.HasPrefix(odd.first[0], "Inst something") {
		t.Errorf("apt: %d rows read of 2, %d lines not read: %q", len(apt), odd.n, odd.first)
	}
}
