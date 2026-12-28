// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"reflect"
	"testing"
)

// Each piece of output below was printed by that package manager on a real
// system when asked what an upgrade would install.

func TestParseDnfTransaction(t *testing.T) {
	out := `Last metadata expiration check: 2:23:06 ago on Wed Oct  7 15:08:00 2026.
Dependencies resolved.
================================================================================
 Package                  Arch     Version                       Repo      Size
================================================================================
Upgrading:
 glibc                    x86_64   2.34-275.el9_8                baseos   2.0 M
 glibc-common             x86_64   2.34-275.el9_8                baseos   299 k
 openssh-server           x86_64   9.9p1-12.el9_8.rocky.0.1      baseos   545 k
Installing dependencies:
 tzdata                   noarch   2026a-1.el9                   baseos   433 k

Transaction Summary
================================================================================
Upgrade  3 Packages

Total download size: 6.1 M
Operation aborted.
`
	want := []string{"glibc", "glibc.x86_64", "glibc-common", "glibc-common.x86_64", "openssh-server", "openssh-server.x86_64", "tzdata", "tzdata.noarch"}
	if got := parseDnfTransaction(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parseDnfTransaction = %v", got)
	}
}

func TestParseZypperDryRun(t *testing.T) {
	out := `<?xml version='1.0'?>
<stream>
<install-summary download-size="22872044" packages-to-change="33" need-restart="0" need-reboot="0">
<to-upgrade>
<solvable type="package" name="cloud-init" edition="25.1.3-150400.15.7.6" arch="x86_64" repository="repo-sle-update" edition-old="23.3-lp156.3.9" arch-old="x86_64" summary="Cloud node initialization tool">
<description>Cloud-init is an init script that initializes a cloud node (VM)
according to the fetched configuration data from the admin node.</description></solvable>
</to-upgrade>
<to-install>
<solvable type="package" name="libpython3_11-1_0" edition="3.11.15-150600.3.53.1" arch="x86_64" repository="repo-sle-update" summary="Python Interpreter shared library">
<description>Python is an interpreted language.</description></solvable>
<solvable type="package" name="python311" edition="3.11.15-150600.3.53.1" arch="x86_64" repository="repo-sle-update" summary="Python 3 Interpreter">
</solvable>
</to-install>
</install-summary>
</stream>
`
	if got := parseZypperDryRun(out); !reflect.DeepEqual(got, []string{"cloud-init", "libpython3_11-1_0", "python311"}) {
		t.Errorf("parseZypperDryRun = %v", got)
	}
}

func TestParseApkSimulation(t *testing.T) {
	out := `(1/16) Upgrading musl (1.2.5-r0 -> 1.2.5-r3)
(2/16) Upgrading busybox (1.36.1-r28 -> 1.36.1-r31)
(6/16) Upgrading alpine-conf (3.18.0-r0 -> 3.18.1-r1)
(13/16) Installing libzstd (1.5.6-r0)
OK: 164 MiB in 78 packages
`
	if got := parseApkSimulation(out); !reflect.DeepEqual(got, []string{"musl", "busybox", "alpine-conf", "libzstd"}) {
		t.Errorf("parseApkSimulation = %v", got)
	}
}

func TestParseOpkgNoAction(t *testing.T) {
	out := `Upgrading luci-app-opkg on root from git-23.009.82915-ec3aac4 to git-25.222.75657-7ce34fe...
Downloading https://downloads.openwrt.org/releases/23.05.0/packages/x86_64/luci/luci-app-opkg_git-25.222.75657-7ce34fe_all.ipk
Upgrading luci-mod-system on root from git-23.118.78765-58f7b27 to git-25.222.75657-7ce34fe...
Installing libubox20230523 (2023-05-23-75a3b870-1) to root...
`
	if got := parseOpkgNoAction(out); !reflect.DeepEqual(got, []string{"luci-app-opkg", "luci-mod-system", "libubox20230523"}) {
		t.Errorf("parseOpkgNoAction = %v", got)
	}
}

func TestParsePkgDryRun(t *testing.T) {
	out := "Checking for upgrades (172 candidates): .......... done\n" +
		"The following 171 package(s) will be affected (of 0 checked):\n\n" +
		"Installed packages to be UPGRADED:\n" +
		"\tFreeBSD-acct-dbg: 15.0 -> 15.0p14 [FreeBSD-base]\n" +
		"\tFreeBSD-audit: 15.0 -> 15.0p14 [FreeBSD-base]\n" +
		"\ncurl: 8.14 is not a package line\n" +
		"New packages to be INSTALLED:\n" +
		"\tlibnghttp3: 1.6.0 [FreeBSD-ports]\n\n" +
		"Number of packages to be upgraded: 2\n"
	if got := parsePkgDryRun(out); !reflect.DeepEqual(got, []string{"FreeBSD-acct-dbg", "FreeBSD-audit", "libnghttp3"}) {
		t.Errorf("parsePkgDryRun = %v", got)
	}
}

// Every package manager that installs chosen packages one by one can be
// asked what that would bring with it.
func TestEveryPackageKindCanBeTried(t *testing.T) {
	for _, p := range []Provider{aptProvider{}, dnfProvider{}, zypperProvider{}, apkProvider{}, opkgProvider{}, pkgProvider{}} {
		if _, ok := p.(Simulator); !ok {
			t.Errorf("%s cannot be tried", p.Name())
		}
	}
}
