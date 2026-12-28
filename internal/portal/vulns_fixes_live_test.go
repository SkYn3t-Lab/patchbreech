// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStoreFixesAndBehind holds what the database answers about the
// updates that fix vulnerabilities, and about the packages an update waits
// for, to what every device's list gives (vulnsIn, behindIn), on a real
// server. The lists have the cases that matter: two devices of one name;
// names that differ in case; an apt update with an architecture and one
// without for the same package on one device; dnf updates with an
// architecture, with a full stop that is none, and with nothing before the
// full stop; a zypper update, whose name is kept whole; a flatpak with two
// branches behind on one device, one of them behind on another, a third
// device that has it in one branch and so by its ID alone, and one named
// with its architecture; an update held
// back; one with no version to install; one of a kind that is for no
// installed package; a device whose access was ended and one that never
// reported.
func TestPgLiveStoreFixesAndBehind(t *testing.T) {
	s := pgLiveStore(t, pgLiveDatabase(t))
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	fix := func(provider, name, target string, cves ...string) model.Update {
		return model.Update{Provider: provider, Name: name, Current: "1", Target: target, Security: len(cves) > 0, Severity: "important", CVEs: cves}
	}
	held := fix("snap", "core", "2", "CVE-2030-0003")
	held.Blocked = "held by the administrator"
	lists := map[string][]model.Update{
		"Beta": {
			fix("apt", "openssl:amd64", "2", "CVE-2030-0001"),
			fix("dnf", "openssl-libs.x86_64", "2", "CVE-2030-0001", "CVE-2030-0002"),
			fix("dnf5", "odd.name", "2"),
			fix("dnf", ".noarch", "2"),
			fix("dnf", "tool.noarch", "2", "CVE-2030-0002"),
			fix("zypper", "zlib.x86_64", "2"),
			held,
			fix("windows-update", "KB5000001", "2", "CVE-2030-0003"),
			fix("apt", "curl", "", "CVE-2030-0002"),
			fix("flatpak", "org.example.Platform//23.08", "2"),
			fix("flatpak", "org.example.Platform//24.08", "2"),
			fix("apk", "busybox", "2"),
		},
		"alpha": {fix("apt", "openssl", "2", "CVE-2030-0001"), fix("apt", "openssl:i386", "2", "CVE-2030-0001"), fix("pacman", "zlib", "2"),
			fix("apk", "busybox", "3"), fix("yum", "tool.noarch", "2"),
			fix("flatpak", "org.example.Platform//24.08", "2"), fix("flatpak", "org.example.App/x86_64/stable", "2")},
		"alpha2": {fix("apt", "openssl", "2", "CVE-2030-0001"), fix("zypper", "tool", "2"), fix("flatpak", "org.example.Platform", "2")},
		"ended":  {fix("apt", "openssl", "2", "CVE-2030-0001", "CVE-2030-0009")},
	}
	var flat []Device
	for i, name := range []string{"Beta", "alpha", "alpha2", "ended", "never-reported"} {
		d := &Device{ID: fmt.Sprintf("eeeeeeeeee%02d", i), Name: name, Enrolled: now, LastSeen: now, Revoked: name == "ended"}
		if name == "alpha2" {
			d.Name = "alpha" // two devices of one name, told apart by their IDs
		}
		if list, ok := lists[name]; ok {
			d.Report = &model.Report{Hostname: d.Name, OS: "linux", Providers: []string{"apt"}, Updates: list}
		}
		s.saveDevice(d)
		flat = append(flat, *d)
	}
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}

	rows, _ := vulnsOf(flat)
	ids := []string{"CVE-0000-0000"}
	for _, v := range rows {
		ids = append(ids, v.ID)
	}
	if len(rows) != 3 {
		t.Fatalf("the lists were meant to hold three vulnerabilities, and hold %d", len(rows))
	}
	fixes, err := s.vulnFixes(ids, "")
	if want := fixesOf(rows, ids, ""); err != nil || !reflect.DeepEqual(fixes, want) {
		t.Fatalf("the updates that fix each, from the database: %+v %v\nfrom the lists: %+v", fixes, err, want)
	}
	// Said outright, so that both being wrong the same way would show.
	var first []string
	for _, f := range fixes["CVE-2030-0001"] {
		first = append(first, f.DeviceID[10:]+" "+f.Device+" "+f.Provider+" "+f.Name)
	}
	if want := []string{"01 alpha apt openssl", "01 alpha apt openssl:i386", "02 alpha apt openssl",
		"00 Beta apt openssl:amd64", "00 Beta dnf openssl-libs.x86_64"}; !reflect.DeepEqual(first, want) {
		t.Errorf("the fixes of the first vulnerability, by device and in the order reported:\n  %q\nwant\n  %q", first, want)
	}
	if held := fixes["CVE-2030-0003"]; len(held) != 2 || held[0].Takes != "" || held[1].Takes == "" {
		t.Errorf("an update held back is listed, and takes nothing; one that can be installed says what it takes: %+v", held)
	}
	for _, d := range flat {
		one, err := s.vulnFixes(ids, d.ID)
		if want := fixesOf(rows, ids, d.ID); err != nil || !reflect.DeepEqual(one, want) {
			t.Errorf("the updates that fix each on %s (%s), from the database: %+v %v\nfrom the lists: %+v", d.ID, d.Name, one, err, want)
		}
	}
	if none, err := s.vulnFixes(nil, ""); err != nil || len(none) != 0 {
		t.Errorf("asked about no vulnerability: %+v %v", none, err)
	}

	want := behindOf(flat)
	// Asked about every package an update waits for and one that none does.
	asked := []softwareName{{"apt", "bash"}}
	for key := range want {
		kind, name, _ := strings.Cut(key, "\x00")
		asked = append(asked, softwareName{kind, name})
	}
	behind, err := s.softwareBehind(asked)
	for _, b := range want {
		sortItems(b.Items)
	}
	if err != nil || !reflect.DeepEqual(behind, want) {
		t.Fatalf("the packages an update waits for, from the database: %v %v\nfrom the lists: %v", behindSaid(behind), err, behindSaid(want))
	}
	// Each name has its own count of devices, and a package whose updates
	// go by more than one name has no count of its own (said here as 0).
	// One update offered at two versions is one name on two devices, and
	// three programs' names for one rpm package are three names.
	if got, want := behindSaid(behind), "apk:busybox=2[apk/busybox(2)] | apt:openssl=0[apt/openssl(2) apt/openssl:amd64(1) apt/openssl:i386(1)] | "+
		"flatpak:org.example.App=1[flatpak/org.example.App/x86_64/stable(1)] flatpak:org.example.Platform=0[flatpak/org.example.Platform(1) flatpak/org.example.Platform//23.08(1) flatpak/org.example.Platform//24.08(2)] | "+
		"pacman:zlib=1[pacman/zlib(1)] | "+
		"rpm:.noarch=1[dnf/.noarch(1)] rpm:odd.name=1[dnf5/odd.name(1)] rpm:openssl-libs=1[dnf/openssl-libs.x86_64(1)] rpm:tool=0[dnf/tool.noarch(1) yum/tool.noarch(1) zypper/tool(1)] rpm:zlib.x86_64=1[zypper/zlib.x86_64(1)]"; got != want {
		t.Errorf("the packages an update waits for:\n  %s\nwant\n  %s", got, want)
	}
	// Asked about one package, the answer is about that one; about none, or
	// about one nothing waits for, it is empty.
	if one, err := s.softwareBehind([]softwareName{{"apt", "openssl"}, {"apt", "bash"}}); err != nil || len(one) != 1 || one[softwareKey("apt", "openssl")] == nil || len(one[softwareKey("apt", "openssl")].Items) != 3 || one[softwareKey("apt", "openssl")].Devices != 0 {
		t.Errorf("asked about one package: %v %v", behindSaid(one), err)
	}
	if none, err := s.softwareBehind(nil); err != nil || len(none) != 0 {
		t.Errorf("asked about no package: %v %v", behindSaid(none), err)
	}
}

// behindSaid puts a count of the packages an update waits for into words, by
// kind, for a test to compare and to print.
func behindSaid(behind map[string]*softwareBehind) string {
	out := ""
	for i, kind := range []string{"apk", "apt", "flatpak", "pacman", "rpm"} {
		if i > 0 {
			out += " | "
		}
		var names []string
		for key := range behind {
			if len(key) > len(kind) && key[:len(kind)+1] == kind+"\x00" {
				names = append(names, key[len(kind)+1:])
			}
		}
		sort.Strings(names)
		line := kind + ":"
		for j, name := range names {
			b := behind[softwareKey(kind, name)]
			if j > 0 {
				line += " " + kind + ":"
			}
			line += fmt.Sprintf("%s=%d[", name, b.Devices)
			for k, item := range b.Items {
				if k > 0 {
					line += " "
				}
				line += fmt.Sprintf("%s/%s(%d)", item.Provider, item.Name, b.On[item])
			}
			line += "]"
		}
		out += line
	}
	return out
}
