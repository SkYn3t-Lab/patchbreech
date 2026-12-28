// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package support

// End of support, by system and release.
//
// Every date here was read from the publisher's own page, named with the
// day it was read. Nothing comes from a site that collects such dates. A
// release that is not listed is "not known", never "supported".
//
// What the two dates mean, the same for every system:
//
//	Ends      the last day the publisher gives fixes for security faults
//	          to anyone running the release, with nothing more to buy or
//	          switch on.
//	Extended  the last day of the longer support the same publisher
//	          offers after that, where it offers one. ExtendedName says
//	          what it is called.
//
// A date is a day ("2029-05-31") or, where the publisher names only a
// month, a month ("2026-09"), which counts to its last day.
//
// Keeping it current: at each release of patchbreech, and whenever a
// verdict says the table is old, open the page in each Source, correct the
// rows and set Read to that day. lifeStaleDays is how old a reading may be
// before every answer built on it says so.

// lifeStaleDays is the age, in days, past which a reading of a publisher's
// page is called old.
const lifeStaleDays = 180

// lifeRelease is one release of a system.
type lifeRelease struct {
	// Release is what the version the inventory reports must begin with,
	// in whole dotted parts: "24.04", "9", "3.20".
	Release string
	Name    string
	Ends    string
	// Expected marks an end the publisher calls expected or changeable.
	Expected bool
	Extended string
}

// lifeSystem is one system as its publisher supports it.
type lifeSystem struct {
	// ID is the name the system gives itself in os-release, which the
	// inventory reports as SystemID.
	ID   string
	Name string
	// Parts is how many dotted parts of the version name a release.
	Parts int
	// Rolling systems have no releases: the newest packages are the system.
	Rolling      bool
	ExtendedName string
	// Note is a sentence added to every verdict about this system.
	Note     string
	Source   string
	Read     string
	Releases []lifeRelease
}

const lifeMinorNote = "Only the newest minor release gets fixes, so this holds while its updates are installed."

var lifeSystems = []lifeSystem{
	{
		ID: "ubuntu", Name: "Ubuntu", Parts: 2,
		ExtendedName: "Expanded Security Maintenance, which comes with Ubuntu Pro",
		Source:       "https://git.launchpad.net/ubuntu/+source/distro-info-data/plain/ubuntu.csv",
		Read:         "2026-10-07",
		Releases: []lifeRelease{
			{Release: "16.04", Name: "16.04 LTS", Ends: "2021-04-30", Extended: "2026-04-23"},
			{Release: "18.04", Name: "18.04 LTS", Ends: "2023-05-31", Extended: "2028-04-26"},
			{Release: "20.04", Name: "20.04 LTS", Ends: "2025-05-29", Extended: "2030-04-23"},
			{Release: "22.04", Name: "22.04 LTS", Ends: "2027-06-01", Extended: "2032-04-21"},
			{Release: "22.10", Name: "22.10", Ends: "2023-07-20"},
			{Release: "23.04", Name: "23.04", Ends: "2024-01-25"},
			{Release: "23.10", Name: "23.10", Ends: "2024-07-11"},
			{Release: "24.04", Name: "24.04 LTS", Ends: "2029-05-31", Extended: "2034-04-25"},
			{Release: "24.10", Name: "24.10", Ends: "2025-07-10"},
			{Release: "25.04", Name: "25.04", Ends: "2026-01-15"},
			{Release: "25.10", Name: "25.10", Ends: "2026-07-09"},
			{Release: "26.04", Name: "26.04 LTS", Ends: "2031-05-29", Extended: "2036-04-23"},
			{Release: "26.10", Name: "26.10", Ends: "2027-07-15"},
		},
	},
	{
		// Ends is the day before Debian's long term support team takes a
		// release over from its security team, as the schedule on this page
		// gives it. Debian's other pages give later days for some releases
		// (the day of the last point release); the earliest is used.
		ID: "debian", Name: "Debian", Parts: 1,
		ExtendedName: "Debian LTS, which needs nothing more than the release's own security archive",
		Source:       "https://wiki.debian.org/LTS",
		Read:         "2026-10-07",
		Releases: []lifeRelease{
			{Release: "9", Name: "9 (stretch)", Ends: "2020-07-05", Extended: "2022-06-30"},
			{Release: "10", Name: "10 (buster)", Ends: "2022-07-31", Extended: "2024-06-30"},
			{Release: "11", Name: "11 (bullseye)", Ends: "2024-08-14", Extended: "2026-08-31"},
			{Release: "12", Name: "12 (bookworm)", Ends: "2026-06-10", Extended: "2028-06-30"},
			{Release: "13", Name: "13 (trixie)", Ends: "2028-08-08", Expected: true, Extended: "2030-06-30"},
		},
	},
	{
		// Ends is the end of maintenance support.
		ID: "rhel", Name: "Red Hat Enterprise Linux", Parts: 1,
		ExtendedName: "the Extended Life Cycle Support add-on, which is bought",
		Note:         lifeMinorNote,
		Source:       "https://access.redhat.com/product-life-cycles/api/v1/products?name=Red%20Hat%20Enterprise%20Linux",
		Read:         "2026-10-07",
		Releases: []lifeRelease{
			{Release: "8", Name: "8", Ends: "2029-05-31", Extended: "2033-05-31"},
			{Release: "9", Name: "9", Ends: "2032-05-31", Extended: "2036-05-31"},
			{Release: "10", Name: "10", Ends: "2035-05-31", Extended: "2039-05-31"},
		},
	},
	{
		ID: "rocky", Name: "Rocky Linux", Parts: 1,
		Note:   lifeMinorNote,
		Source: "https://docs.rockylinux.org/releases/",
		Read:   "2026-10-07",
		Releases: []lifeRelease{
			{Release: "8", Name: "8", Ends: "2029-05-31"},
			{Release: "9", Name: "9", Ends: "2032-05-31"},
			{Release: "10", Name: "10", Ends: "2035-05-31"},
		},
	},
	{
		ID: "almalinux", Name: "AlmaLinux", Parts: 1,
		Note:   lifeMinorNote,
		Source: "https://wiki.almalinux.org/release-notes/",
		Read:   "2026-10-07",
		Releases: []lifeRelease{
			{Release: "8", Name: "8", Ends: "2029-05-31"},
			{Release: "9", Name: "9", Ends: "2032-05-31"},
			{Release: "10", Name: "10", Ends: "2035-05-31"},
		},
	},
	{
		// Fedora ends a release four weeks after the release two after it,
		// so the end of a current release moves if that one is late.
		ID: "fedora", Name: "Fedora Linux", Parts: 1,
		Source: "https://bodhi.fedoraproject.org/releases/?rows_per_page=100&exclude_archived=false",
		Read:   "2026-10-07",
		Releases: []lifeRelease{
			{Release: "36", Name: "36", Ends: "2023-05-16"},
			{Release: "37", Name: "37", Ends: "2023-12-05"},
			{Release: "38", Name: "38", Ends: "2024-05-21"},
			{Release: "39", Name: "39", Ends: "2024-11-26"},
			{Release: "40", Name: "40", Ends: "2025-05-13"},
			{Release: "41", Name: "41", Ends: "2025-12-15"},
			{Release: "42", Name: "42", Ends: "2026-05-27"},
			{Release: "43", Name: "43", Ends: "2026-12-02", Expected: true},
			{Release: "44", Name: "44", Ends: "2027-06-02", Expected: true},
		},
	},
	{
		// Ends is the end of general support for the service pack.
		ID: "sles", Name: "SUSE Linux Enterprise Server", Parts: 2,
		ExtendedName: "Long Term Service Pack Support, which is bought",
		Source:       "https://www.suse.com/lifecycle/",
		Read:         "2026-10-07",
		Releases: []lifeRelease{
			{Release: "12.5", Name: "12 SP5", Ends: "2024-10-31", Extended: "2027-10-31"},
			{Release: "15", Name: "15", Ends: "2019-12-31", Extended: "2022-12-31"},
			{Release: "15.1", Name: "15 SP1", Ends: "2021-01-31", Extended: "2024-01-31"},
			{Release: "15.2", Name: "15 SP2", Ends: "2021-12-31", Extended: "2024-12-31"},
			{Release: "15.3", Name: "15 SP3", Ends: "2022-12-31", Extended: "2025-12-31"},
			{Release: "15.4", Name: "15 SP4", Ends: "2023-12-31", Extended: "2026-12-31"},
			{Release: "15.5", Name: "15 SP5", Ends: "2024-12-31", Extended: "2027-12-31"},
			{Release: "15.6", Name: "15 SP6", Ends: "2025-12-31", Extended: "2028-12-31"},
			{Release: "15.7", Name: "15 SP7", Ends: "2031-07-31", Extended: "2034-07-31"},
			{Release: "16.0", Name: "16.0", Ends: "2027-11-30", Extended: "2030-11-30"},
		},
	},
	{
		ID: "opensuse-leap", Name: "openSUSE Leap", Parts: 2,
		Source: "https://en.opensuse.org/Lifetime",
		Read:   "2026-10-07",
		Releases: []lifeRelease{
			{Release: "15.3", Name: "15.3", Ends: "2022-12-31"},
			{Release: "15.4", Name: "15.4", Ends: "2023-12-31"},
			{Release: "15.5", Name: "15.5", Ends: "2024-12-31"},
			{Release: "15.6", Name: "15.6", Ends: "2026-04-30"},
			{Release: "16.0", Name: "16.0", Ends: "2027-10", Expected: true},
		},
	},
	{
		ID: "opensuse-tumbleweed", Name: "openSUSE Tumbleweed", Rolling: true,
		Source: "https://en.opensuse.org/Lifetime",
		Read:   "2026-10-07",
	},
	{
		ID: "alpine", Name: "Alpine Linux", Parts: 2,
		Note:   "The date is for the main repository. Alpine supports the community repository only until the next release.",
		Source: "https://alpinelinux.org/releases/",
		Read:   "2026-10-07",
		Releases: []lifeRelease{
			{Release: "3.14", Name: "3.14", Ends: "2023-05-01"},
			{Release: "3.15", Name: "3.15", Ends: "2023-11-01"},
			{Release: "3.16", Name: "3.16", Ends: "2024-05-23"},
			{Release: "3.17", Name: "3.17", Ends: "2024-11-22"},
			{Release: "3.18", Name: "3.18", Ends: "2025-05-09"},
			{Release: "3.19", Name: "3.19", Ends: "2025-11-01"},
			{Release: "3.20", Name: "3.20", Ends: "2026-04-01"},
			{Release: "3.21", Name: "3.21", Ends: "2026-11-01"},
			{Release: "3.22", Name: "3.22", Ends: "2027-05-01"},
			{Release: "3.23", Name: "3.23", Ends: "2027-11-01"},
			{Release: "3.24", Name: "3.24", Ends: "2028-06-01"},
		},
	},
	{
		// Only the two newest releases get fixes (the FAQ's page on the
		// flavors), so a release ends the day the second one after it is
		// published; the days are those on the releases' own pages.
		ID: "openbsd", Name: "OpenBSD", Parts: 2,
		Source: "https://www.openbsd.org/faq/faq5.html",
		Read:   "2026-12-28",
		Releases: []lifeRelease{
			{Release: "7.4", Name: "7.4", Ends: "2024-10-08"},
			{Release: "7.5", Name: "7.5", Ends: "2025-04-28"},
			{Release: "7.6", Name: "7.6", Ends: "2025-10-22"},
			{Release: "7.7", Name: "7.7", Ends: "2026-05-19"},
			{Release: "7.8", Name: "7.8", Ends: "2026-10-20"},
			{Release: "7.9", Name: "7.9"},
			{Release: "8.0", Name: "8.0"},
		},
	},
	{
		// The page lists the series that get fixes and gives no end dates.
		ID: "netbsd", Name: "NetBSD", Parts: 1,
		Source: "https://www.netbsd.org/releases/",
		Read:   "2026-12-28",
		Releases: []lifeRelease{
			{Release: "10", Name: "10"},
			{Release: "11", Name: "11"},
		},
	},
	{
		ID: "nixos", Name: "NixOS", Parts: 2,
		Source: "https://nixos.org/blog/announcements/",
		Read:   "2026-12-28",
		Releases: []lifeRelease{
			{Release: "24.11", Name: "24.11", Ends: "2025-06-30"},
			{Release: "25.05", Name: "25.05", Ends: "2025-12-31"},
			{Release: "25.11", Name: "25.11", Ends: "2026-06-30"},
			{Release: "26.05", Name: "26.05", Ends: "2026-12-31"},
			{Release: "26.11", Name: "26.11", Ends: "2027-06-30"},
		},
	},
	{
		ID: "omnios", Name: "OmniOS", Parts: 1,
		Source: "https://omnios.org/schedule",
		Read:   "2026-12-28",
		Releases: []lifeRelease{
			{Release: "151046", Name: "r151046", Ends: "2026-05-01"},
			{Release: "151054", Name: "r151054", Ends: "2028-05-01"},
			{Release: "151056", Name: "r151056", Ends: "2026-11-02"},
			{Release: "151058", Name: "r151058", Ends: "2027-05-03"},
			{Release: "151060", Name: "r151060", Ends: "2027-11-01"},
		},
	},
	{
		ID: "openindiana", Name: "OpenIndiana Hipster", Rolling: true,
		Source: "https://www.openindiana.org/",
		Read:   "2026-12-28",
	},
	{
		ID: "guix", Name: "Guix System", Rolling: true,
		Source: "https://guix.gnu.org/manual/devel/en/html_node/Invoking-guix-pull.html",
		Read:   "2026-12-28",
	},
	{
		ID: "xcp-ng", Name: "XCP-ng", Parts: 2,
		Source: "https://docs.xcp-ng.org/releases/",
		Read:   "2026-12-28",
		Releases: []lifeRelease{
			{Release: "8.2", Name: "8.2 LTS", Ends: "2025-09-16"},
			{Release: "8.3", Name: "8.3 LTS", Ends: "2028-11-30"},
		},
	},
	{
		ID: "void", Name: "Void Linux", Rolling: true,
		Source: "https://docs.voidlinux.org/about/index.html",
		Read:   "2026-12-28",
	},
	{
		ID: "gentoo", Name: "Gentoo Linux", Rolling: true,
		Source: "https://wiki.gentoo.org/wiki/FAQ",
		Read:   "2026-12-28",
	},
	{
		// The page for releases still supported calls each end expected;
		// the ones already past are from its list of unsupported releases.
		ID: "freebsd", Name: "FreeBSD", Parts: 2,
		Source: "https://www.freebsd.org/security/",
		Read:   "2026-10-07",
		Releases: []lifeRelease{
			{Release: "13.0", Name: "13.0", Ends: "2022-08-31"},
			{Release: "13.1", Name: "13.1", Ends: "2023-07-31"},
			{Release: "13.2", Name: "13.2", Ends: "2024-06-30"},
			{Release: "13.3", Name: "13.3", Ends: "2024-12-31"},
			{Release: "13.4", Name: "13.4", Ends: "2025-06-30"},
			{Release: "13.5", Name: "13.5", Ends: "2026-04-30"},
			{Release: "14.0", Name: "14.0", Ends: "2024-09-30"},
			{Release: "14.1", Name: "14.1", Ends: "2025-03-31"},
			{Release: "14.2", Name: "14.2", Ends: "2025-09-30"},
			{Release: "14.3", Name: "14.3", Ends: "2026-06-30"},
			{Release: "14.4", Name: "14.4", Ends: "2026-12-31", Expected: true},
			{Release: "14.5", Name: "14.5", Ends: "2027-06-30", Expected: true},
			{Release: "15.0", Name: "15.0", Ends: "2026-09-30"},
			{Release: "15.1", Name: "15.1", Ends: "2027-03-31", Expected: true},
		},
	},
	{
		// OpenWrt names a month, and for its newest release no end yet.
		ID: "openwrt", Name: "OpenWrt", Parts: 2,
		Source: "https://openwrt.org/docs/guide-developer/security",
		Read:   "2026-10-07",
		Releases: []lifeRelease{
			{Release: "19.07", Name: "19.07", Ends: "2022-04"},
			{Release: "21.02", Name: "21.02", Ends: "2023-05"},
			{Release: "22.03", Name: "22.03", Ends: "2024-07"},
			{Release: "23.05", Name: "23.05", Ends: "2025-08"},
			{Release: "24.10", Name: "24.10", Ends: "2026-09"},
			{Release: "25.12", Name: "25.12"},
		},
	},
	{
		ID: "arch", Name: "Arch Linux", Rolling: true,
		Source: "https://archlinux.org/about/",
		Read:   "2026-10-07",
	},
}

// Windows names its releases by build, and the same build ends on
// different days for different editions, so it has a table of its own. The
// inventory reports the version as "10.0." and the build, and the edition
// in the system's name.
//
// For the editions with mainstream and extended support (Windows Server
// and the long-term servicing editions) Ends is the end of extended
// support, the last day of security updates.

// lifeWindowsRelease is one build of Windows for one group of editions.
type lifeWindowsRelease struct {
	Build   string
	Product string // "Windows 11", "Windows 10" or "Windows Server", as the system's name has it
	// Editions is which editions the row is for: "home" (Home and the Pro
	// editions), "enterprise" (Enterprise and Education), "ltsc",
	// "iot-ltsc" or "server".
	Editions string
	Name     string
	Ends     string
	Note     string
}

const (
	lifeWindowsRead   = "2026-10-07"
	lifeWindowsSource = "https://learn.microsoft.com/en-us/windows/release-health/windows11-release-information"
	// The pages the rows for Windows 10 and Windows Server were read from,
	// and the two that give the days for versions the first no longer lists.
	lifeWindows10Source     = "https://learn.microsoft.com/en-us/windows/release-health/release-information"
	lifeWindowsServerSource = "https://learn.microsoft.com/en-us/windows/release-health/windows-server-release-info"
	lifeHyperVSource        = "https://learn.microsoft.com/en-us/lifecycle/products/hyperv-server-2019"
	lifeWindowsOlderSource  = "https://learn.microsoft.com/en-us/lifecycle/products/windows-11-home-and-pro"
	lifeWindowsOlderSource2 = "https://learn.microsoft.com/en-us/lifecycle/products/windows-11-enterprise-and-education"
	lifeWindows10Note       = "Microsoft sells Extended Security Updates for Windows 10 after that, to organizations for at most three years."
)

var lifeWindows = []lifeWindowsRelease{
	{Build: "22000", Product: "Windows 11", Editions: "home", Name: "Windows 11, version 21H2", Ends: "2023-10-10"},
	{Build: "22000", Product: "Windows 11", Editions: "enterprise", Name: "Windows 11, version 21H2", Ends: "2024-10-08"},
	{Build: "22621", Product: "Windows 11", Editions: "home", Name: "Windows 11, version 22H2", Ends: "2024-10-08"},
	{Build: "22621", Product: "Windows 11", Editions: "enterprise", Name: "Windows 11, version 22H2", Ends: "2025-10-14"},
	{Build: "22631", Product: "Windows 11", Editions: "home", Name: "Windows 11, version 23H2", Ends: "2025-11-11"},
	{Build: "22631", Product: "Windows 11", Editions: "enterprise", Name: "Windows 11, version 23H2", Ends: "2026-11-10"},
	{Build: "26100", Product: "Windows 11", Editions: "home", Name: "Windows 11, version 24H2", Ends: "2026-10-13"},
	{Build: "26100", Product: "Windows 11", Editions: "enterprise", Name: "Windows 11, version 24H2", Ends: "2027-10-12"},
	{Build: "26200", Product: "Windows 11", Editions: "home", Name: "Windows 11, version 25H2", Ends: "2027-10-12"},
	{Build: "26200", Product: "Windows 11", Editions: "enterprise", Name: "Windows 11, version 25H2", Ends: "2028-10-10"},
	{Build: "28000", Product: "Windows 11", Editions: "home", Name: "Windows 11, version 26H1", Ends: "2028-03-14"},
	{Build: "28000", Product: "Windows 11", Editions: "enterprise", Name: "Windows 11, version 26H1", Ends: "2029-03-13"},
	{Build: "26300", Product: "Windows 11", Editions: "home", Name: "Windows 11, version 26H2", Ends: "2028-10-10"},
	{Build: "26300", Product: "Windows 11", Editions: "enterprise", Name: "Windows 11, version 26H2", Ends: "2029-10-09"},
	{Build: "26100", Product: "Windows 11", Editions: "ltsc", Name: "Windows 11 Enterprise LTSC 2024", Ends: "2029-10-09"},
	{Build: "26100", Product: "Windows 11", Editions: "iot-ltsc", Name: "Windows 11 IoT Enterprise LTSC 2024", Ends: "2034-10-10"},

	{Build: "19045", Product: "Windows 10", Editions: "home", Name: "Windows 10, version 22H2", Ends: "2025-10-14", Note: lifeWindows10Note},
	{Build: "19045", Product: "Windows 10", Editions: "enterprise", Name: "Windows 10, version 22H2", Ends: "2025-10-14", Note: lifeWindows10Note},
	{Build: "19044", Product: "Windows 10", Editions: "ltsc", Name: "Windows 10 Enterprise LTSC 2021", Ends: "2027-01-12"},
	{Build: "19044", Product: "Windows 10", Editions: "iot-ltsc", Name: "Windows 10 IoT Enterprise LTSC 2021", Ends: "2032-01-13"},
	{Build: "17763", Product: "Windows 10", Editions: "ltsc", Name: "Windows 10 Enterprise LTSC 2019", Ends: "2029-01-09"},
	{Build: "17763", Product: "Windows 10", Editions: "iot-ltsc", Name: "Windows 10 IoT Enterprise LTSC 2019", Ends: "2029-01-09"},
	{Build: "14393", Product: "Windows 10", Editions: "ltsc", Name: "Windows 10 Enterprise LTSB 2016", Ends: "2026-10-13"},
	{Build: "14393", Product: "Windows 10", Editions: "iot-ltsc", Name: "Windows 10 IoT Enterprise LTSB 2016", Ends: "2026-10-13"},

	// Hyper-V Server, the free edition that only runs virtual machines
	// (Microsoft's lifecycle pages "hyperv-server-2016" and "-2019").
	{Build: "14393", Product: "Hyper-V Server", Editions: "hyper-v", Name: "Hyper-V Server 2016", Ends: "2027-01-12"},
	{Build: "17763", Product: "Hyper-V Server", Editions: "hyper-v", Name: "Hyper-V Server 2019", Ends: "2029-01-09"},
	{Build: "14393", Product: "Windows Server", Editions: "server", Name: "Windows Server 2016", Ends: "2027-01-12"},
	{Build: "17763", Product: "Windows Server", Editions: "server", Name: "Windows Server 2019", Ends: "2029-01-09"},
	{Build: "20348", Product: "Windows Server", Editions: "server", Name: "Windows Server 2022", Ends: "2031-10-14"},
	{Build: "26100", Product: "Windows Server", Editions: "server", Name: "Windows Server 2025", Ends: "2034-11-14"},
}
