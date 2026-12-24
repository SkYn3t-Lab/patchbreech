// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func lifeTestDay(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// Every row of the tables must be readable and consistent, so that a slip
// in editing them fails here and not in front of a person.
func TestLifeTable(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range lifeSystems {
		if s.ID == "" || s.ID != strings.ToLower(s.ID) || s.Name == "" {
			t.Errorf("system %q: needs a lower-case ID and a name", s.ID)
		}
		if seen[s.ID] {
			t.Errorf("system %q is listed twice", s.ID)
		}
		seen[s.ID] = true
		if !strings.HasPrefix(s.Source, "https://") {
			t.Errorf("%s: the source %q is not an https address", s.ID, s.Source)
		}
		if _, err := time.Parse("2006-01-02", s.Read); err != nil {
			t.Errorf("%s: the day it was read, %q, is not a day", s.ID, s.Read)
		}
		if s.Rolling != (len(s.Releases) == 0) {
			t.Errorf("%s: a rolling system has no releases, and any other has some", s.ID)
		}
		releases := map[string]bool{}
		for _, r := range s.Releases {
			if releases[r.Release] {
				t.Errorf("%s %s is listed twice", s.ID, r.Release)
			}
			releases[r.Release] = true
			if r.Name == "" || lifeKey(r.Release, s.Parts) != r.Release {
				t.Errorf("%s %q: a release is at most %d numbers joined by dots, and has a name", s.ID, r.Release, s.Parts)
			}
			if r.Ends == "" {
				if r.Extended != "" || r.Expected {
					t.Errorf("%s %s: no end, yet more is said about it", s.ID, r.Release)
				}
				continue
			}
			end, _, err := lifeDay(r.Ends)
			if err != nil {
				t.Errorf("%s %s: %v", s.ID, r.Release, err)
			}
			if r.Extended != "" {
				x, month, err := lifeDay(r.Extended)
				if err != nil || month || !x.After(end) || s.ExtendedName == "" {
					t.Errorf("%s %s: the longer support must be a day after the end, and be named", s.ID, r.Release)
				}
			}
		}
	}
	rows := map[string]bool{}
	for _, r := range lifeWindows {
		key := r.Build + "/" + r.Product + "/" + r.Editions
		if rows[key] {
			t.Errorf("Windows %s is listed twice", key)
		}
		rows[key] = true
		if _, month, err := lifeDay(r.Ends); err != nil || month || !lifeAllDigits(r.Build) || r.Name == "" {
			t.Errorf("Windows %s: needs a build, a name and a day", key)
		}
		switch r.Product + "/" + r.Editions {
		case "Windows 11/home", "Windows 11/enterprise", "Windows 11/ltsc", "Windows 11/iot-ltsc",
			"Windows 10/home", "Windows 10/enterprise", "Windows 10/ltsc", "Windows 10/iot-ltsc", "Windows Server/server":
		default:
			t.Errorf("Windows %s: no such product and editions", key)
		}
	}
	if _, err := time.Parse("2006-01-02", lifeWindowsRead); err != nil {
		t.Error(err)
	}
	if got := lifeTableRead(); got.IsZero() || got.After(lifeTestDay(lifeWindowsRead)) {
		t.Errorf("the oldest reading is %v", got)
	}
}

func TestLifeVerdict(t *testing.T) {
	today := lifeTestDay("2026-10-07")
	cases := []struct {
		what     string
		asset    *model.Asset
		state    string
		ends     string
		words    []string
		extended bool // the longer support is still open
	}{
		// What the four test guests report, read from them on 2026-10-07.
		{"the Ubuntu guest", &model.Asset{System: "Ubuntu 24.04.5 LTS", SystemID: "ubuntu", Version: "24.04"}, LifeSupported, "2029-05-31",
			[]string{"Ubuntu 24.04 LTS is supported until 31 May 2029.", "Expanded Security Maintenance", "25 April 2034"}, true},
		{"the Rocky guest", &model.Asset{System: "Rocky Linux 9.4 (Blue Onyx)", SystemID: "rocky", Version: "9.4"}, LifeSupported, "2032-05-31",
			[]string{"Rocky Linux 9 is supported until 31 May 2032.", "newest minor release"}, false},
		{"the openSUSE guest", &model.Asset{System: "openSUSE Leap 15.6", SystemID: "opensuse-leap", Version: "15.6"}, LifeEnded, "2026-04-30",
			[]string{"Support for openSUSE Leap 15.6 ended on 30 April 2026."}, false},
		{"the Alpine guest", &model.Asset{System: "Alpine Linux v3.20", SystemID: "alpine", Version: "3.20.10"}, LifeEnded, "2026-04-01",
			[]string{"Support for Alpine Linux 3.20 ended on 1 April 2026.", "community repository"}, false},

		// The forms the inventory's scripts print on FreeBSD and Windows.
		{"FreeBSD 14.4", &model.Asset{System: "FreeBSD 14.4-RELEASE-p2", SystemID: "freebsd", Version: "14.4"}, LifeEnding, "2026-12-31",
			[]string{"ends in 85 days, on 31 December 2026", "expected"}, false},
		{"FreeBSD 15.0", &model.Asset{System: "FreeBSD 15.0-RELEASE", SystemID: "freebsd", Version: "15.0"}, LifeEnded, "2026-09-30",
			[]string{"ended on 30 September 2026"}, false},
		{"Windows 11 Pro", &model.Asset{System: "Microsoft Windows 11 Pro", SystemID: "windows", Version: "10.0.26100"}, LifeEnding, "2026-10-13",
			[]string{"Support for Windows 11, version 24H2 ends in 6 days, on 13 October 2026."}, false},
		{"Windows 11 Enterprise", &model.Asset{System: "Microsoft Windows 11 Enterprise", SystemID: "windows", Version: "10.0.26100"}, LifeSupported, "2027-10-12", nil, false},
		{"Windows 11 Pro Education", &model.Asset{System: "Microsoft Windows 11 Pro Education", SystemID: "windows", Version: "10.0.26200"}, LifeSupported, "2027-10-12", nil, false},
		{"Windows 11 Education", &model.Asset{System: "Microsoft Windows 11 Education", SystemID: "windows", Version: "10.0.26200"}, LifeSupported, "2028-10-10", nil, false},
		{"Windows 11 Enterprise LTSC", &model.Asset{System: "Microsoft Windows 11 Enterprise LTSC", SystemID: "windows", Version: "10.0.26100"}, LifeSupported, "2029-10-09", nil, false},
		{"Windows 11 IoT Enterprise LTSC", &model.Asset{System: "Microsoft Windows 11 IoT Enterprise LTSC", SystemID: "windows", Version: "10.0.26100"}, LifeSupported, "2034-10-10", nil, false},
		{"Windows 10 Pro", &model.Asset{System: "Microsoft Windows 10 Pro", SystemID: "windows", Version: "10.0.19045"}, LifeEnded, "2025-10-14",
			[]string{"ended on 14 October 2025", "Extended Security Updates"}, false},
		{"Windows 10 Enterprise LTSC", &model.Asset{System: "Microsoft Windows 10 Enterprise LTSC", SystemID: "windows", Version: "10.0.19044"}, LifeSupported, "2027-01-12", nil, false},
		{"Windows Server 2022", &model.Asset{System: "Microsoft Windows Server 2022 Standard", SystemID: "windows", Version: "10.0.20348"}, LifeSupported, "2031-10-14",
			[]string{"Windows Server 2022 is supported until 14 October 2031."}, false},
		{"Windows Server 2025", &model.Asset{System: "Microsoft Windows Server 2025 Datacenter", SystemID: "windows", Version: "10.0.26100"}, LifeSupported, "2034-11-14", nil, false},

		// The longer support, open and run out.
		{"Debian 12", &model.Asset{System: "Debian GNU/Linux 12 (bookworm)", SystemID: "debian", Version: "12"}, LifeEnded, "2026-06-10",
			[]string{"ended on 10 June 2026", "still offers Debian LTS", "30 June 2028", "whether this device has it is not known here"}, true},
		{"Ubuntu 16.04", &model.Asset{System: "Ubuntu 16.04.7 LTS", SystemID: "ubuntu", Version: "16.04"}, LifeEnded, "2021-04-30",
			[]string{"ended on 30 April 2021", "ended on 23 April 2026"}, false},
		{"SUSE 15 SP6", &model.Asset{System: "SUSE Linux Enterprise Server 15 SP6", SystemID: "sles", Version: "15.6"}, LifeEnded, "2025-12-31",
			[]string{"Long Term Service Pack Support, which is bought", "31 December 2028"}, true},
		{"SUSE 15", &model.Asset{System: "SUSE Linux Enterprise Server 15", SystemID: "sles", Version: "15"}, LifeEnded, "2019-12-31", nil, false},
		{"Red Hat 9", &model.Asset{System: "Red Hat Enterprise Linux 9.6 (Plow)", SystemID: "rhel", Version: "9.6"}, LifeSupported, "2032-05-31",
			[]string{"Extended Life Cycle Support add-on"}, true},
		{"Fedora 43", &model.Asset{System: "Fedora Linux 43 (Server Edition)", SystemID: "fedora", Version: "43"}, LifeEnding, "2026-12-02",
			[]string{"ends in 56 days", "expected, so it can move"}, false},

		// A month, and no end yet.
		{"OpenWrt 24.10", &model.Asset{System: "OpenWrt 24.10.5", SystemID: "openwrt", Version: "24.10.5"}, LifeEnded, "2026-09-30",
			[]string{"ended in September 2026; its publisher names only the month"}, false},
		{"OpenWrt 25.12", &model.Asset{System: "OpenWrt 25.12.1", SystemID: "openwrt", Version: "25.12.1"}, LifeSupported, "",
			[]string{"is supported, and its publisher has not yet said when that ends"}, false},
		{"openSUSE Leap 16.0", &model.Asset{System: "openSUSE Leap 16.0", SystemID: "opensuse-leap", Version: "16.0"}, LifeSupported, "2027-10-31",
			[]string{"supported until October 2027", "expected"}, false},

		// Rolling.
		{"Arch", &model.Asset{System: "Arch Linux", SystemID: "arch"}, LifeRolling, "", []string{"rolling system"}, false},
		{"Tumbleweed", &model.Asset{System: "openSUSE Tumbleweed", SystemID: "opensuse-tumbleweed", Version: "20261001"}, LifeRolling, "", nil, false},

		// Not known: never "supported".
		{"nothing reported", nil, LifeUnknown, "", []string{"has not reported"}, false},
		{"an empty asset", &model.Asset{}, LifeUnknown, "", nil, false},
		{"a system not in the table", &model.Asset{System: "Linux Mint 22", SystemID: "linuxmint", Version: "22"}, LifeUnknown, "",
			[]string{"carries no end dates for Linux Mint 22"}, false},
		{"a release newer than the table", &model.Asset{System: "Ubuntu 27.04", SystemID: "ubuntu", Version: "27.04"}, LifeUnknown, "",
			[]string{"Ubuntu 27.04 is not a release of Ubuntu in the list"}, false},
		{"a service pack not in the table", &model.Asset{System: "SUSE Linux Enterprise Server 15 SP8", SystemID: "sles", Version: "15.8"}, LifeUnknown, "", nil, false},
		{"no version", &model.Asset{System: "Debian GNU/Linux forky/sid", SystemID: "debian"}, LifeUnknown, "", nil, false},
		{"a version that is not numbers", &model.Asset{System: "OpenWrt SNAPSHOT", SystemID: "openwrt", Version: "SNAPSHOT"}, LifeUnknown, "", nil, false},
		{"Alpine edge", &model.Asset{System: "Alpine Linux edge", SystemID: "alpine", Version: "3.25_alpha20261001"}, LifeUnknown, "", nil, false},
		{"Windows in another language", &model.Asset{System: "Microsoft Windows 11 Professionnel", SystemID: "windows", Version: "10.0.26100"}, LifeUnknown, "",
			[]string{"does not say which edition"}, false},
		{"a Windows build not in the table", &model.Asset{System: "Microsoft Windows 11 Pro", SystemID: "windows", Version: "10.0.29999"}, LifeUnknown, "",
			[]string{"build 29999"}, false},
		{"an old Windows", &model.Asset{System: "Microsoft Windows 8.1 Pro", SystemID: "windows", Version: "6.3.9600"}, LifeUnknown, "", nil, false},
		{"Windows 10 named on a Windows 11 build", &model.Asset{System: "Microsoft Windows 10 Pro", SystemID: "windows", Version: "10.0.26100"}, LifeUnknown, "", nil, false},
		{"Windows 11 IoT Enterprise", &model.Asset{System: "Microsoft Windows 11 IoT Enterprise", SystemID: "windows", Version: "10.0.28000"}, LifeUnknown, "", nil, false},
		{"another server from Microsoft", &model.Asset{System: "Microsoft Hyper-V Server 2019", SystemID: "windows", Version: "10.0.17763"}, LifeUnknown, "", nil, false},
	}
	for _, c := range cases {
		v := lifeVerdict(c.asset, today, 90)
		if v.State != c.state {
			t.Errorf("%s: state %q, want %q (%s)", c.what, v.State, c.state, v.Text)
			continue
		}
		if c.ends == "" && !v.Ends.IsZero() || c.ends != "" && !v.Ends.Equal(lifeTestDay(c.ends)) {
			t.Errorf("%s: ends %v, want %q", c.what, v.Ends, c.ends)
		}
		if v.ExtendedOpen != c.extended {
			t.Errorf("%s: longer support open is %v, want %v", c.what, v.ExtendedOpen, c.extended)
		}
		for _, w := range c.words {
			if !strings.Contains(v.Text, w) {
				t.Errorf("%s: %q does not say %q", c.what, v.Text, w)
			}
		}
		if v.Text == "" || v.Stale {
			t.Errorf("%s: text %q, stale %v", c.what, v.Text, v.Stale)
		}
		if c.state == LifeUnknown && strings.Contains(v.Text, "is supported") {
			t.Errorf("%s: a verdict that is not known says supported: %s", c.what, v.Text)
		}
	}
}

// The day support ends is still a day of support; the next is not.
func TestLifeVerdictOnTheDay(t *testing.T) {
	a := &model.Asset{System: "openSUSE Leap 15.6", SystemID: "opensuse-leap", Version: "15.6"}
	for _, c := range []struct {
		day, state, word string
		days             int
	}{
		{"2026-01-29", LifeSupported, "supported until 30 April 2026", 91},
		{"2026-01-30", LifeEnding, "ends in 90 days", 90},
		{"2026-04-29", LifeEnding, "ends in 1 day,", 1},
		{"2026-04-30", LifeEnding, "ends today", 0},
		{"2026-05-01", LifeEnded, "ended on 30 April 2026", -1},
	} {
		v := lifeVerdict(a, lifeTestDay(c.day).Add(17*time.Hour), 90)
		if v.State != c.state || v.Days != c.days || !strings.Contains(v.Text, c.word) {
			t.Errorf("%s: %s, %d days, %q; want %s, %d days, %q", c.day, v.State, v.Days, v.Text, c.state, c.days, c.word)
		}
	}
	// A month counts to its last day.
	w := &model.Asset{System: "OpenWrt 24.10.5", SystemID: "openwrt", Version: "24.10.5"}
	if v := lifeVerdict(w, lifeTestDay("2026-09-30"), 30); v.State != LifeEnding {
		t.Errorf("on the last day of the month: %s", v.State)
	}
	if v := lifeVerdict(w, lifeTestDay("2026-10-01"), 30); v.State != LifeEnded {
		t.Errorf("on the day after the month: %s", v.State)
	}
}

// A table read long ago says so, and stops answering what was only true
// on the day it was read.
func TestLifeVerdictOldTable(t *testing.T) {
	fresh, old := lifeTestDay("2027-04-05"), lifeTestDay("2027-04-06") // 180 and 181 days after the reading
	ubuntu := &model.Asset{System: "Ubuntu 24.04.5 LTS", SystemID: "ubuntu", Version: "24.04"}
	if v := lifeVerdict(ubuntu, fresh, 90); v.Stale || strings.Contains(v.Text, "days ago") {
		t.Errorf("180 days after the reading: %+v", v)
	}
	v := lifeVerdict(ubuntu, old, 90)
	if !v.Stale || v.State != LifeSupported || !strings.Contains(v.Text, "read from the publisher on 7 October 2026, 181 days ago") {
		t.Errorf("181 days after the reading: %+v", v)
	}
	if !v.Read.Equal(lifeTestDay("2026-10-07")) {
		t.Errorf("read on %v", v.Read)
	}
	// Supported with no end set is not something an old reading can say.
	openwrt := &model.Asset{System: "OpenWrt 25.12.1", SystemID: "openwrt", Version: "25.12.1"}
	if v := lifeVerdict(openwrt, fresh, 90); v.State != LifeSupported {
		t.Errorf("OpenWrt 25.12 from a fresh reading: %s", v.State)
	}
	if v := lifeVerdict(openwrt, old, 90); v.State != LifeUnknown || !v.Stale || !strings.Contains(v.Text, "too long ago") {
		t.Errorf("OpenWrt 25.12 from an old reading: %+v", v)
	}
	for _, a := range []*model.Asset{
		{System: "Arch Linux", SystemID: "arch"},
		{System: "Ubuntu 27.04", SystemID: "ubuntu", Version: "27.04"},
		{System: "Microsoft Windows 11 Pro", SystemID: "windows", Version: "10.0.26200"},
		{System: "Microsoft Windows 11 Pro", SystemID: "windows", Version: "10.0.29999"},
	} {
		if v := lifeVerdict(a, old, 90); !v.Stale || !strings.Contains(v.Text, "181 days ago") {
			t.Errorf("%s from an old reading does not say so: %+v", a.System, v)
		}
	}
	if lifeTableStale(fresh) || !lifeTableStale(old) {
		t.Error("the table's own age is not told by lifeTableStale")
	}
}
