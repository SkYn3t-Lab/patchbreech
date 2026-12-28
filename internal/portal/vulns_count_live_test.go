// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStoreVulnCounts holds the database's count of the
// vulnerabilities with a fix waiting to what working them out from every
// device's list gives (vulnsIn), on a real server, over devices whose lists
// have every case there is: a vulnerability fixed by updates of different
// ratings, on one device and on several; one named twice by one update; a
// rating that is none of the four; a security fix that names nothing; an
// update that names a vulnerability and is not marked as a security fix;
// one held back; one with no version to install; a device whose access
// was ended; and a device that has reported nothing. It is asked again
// after lists change, and when there is nothing at all.
func TestPgLiveStoreVulnCounts(t *testing.T) {
	s := pgLiveStore(t, pgLiveDatabase(t))
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	agree := func(when string, devices []*Device) vulnTotals {
		t.Helper()
		if err := s.commit(); err != nil {
			t.Fatal(err)
		}
		flat := make([]Device, len(devices))
		for i, d := range devices {
			flat[i] = *d
		}
		rows, want := vulnsOf(flat)
		got, err := s.vulnCounts()
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: the database counts %+v, and the lists give %+v", when, got, want)
		}
		// The page's lines: the same vulnerabilities, rated the same, fixed
		// by the same updates, waited for by as many devices, in the same
		// order.
		lines, err := s.vulnLines()
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if wantLines := linesOf(rows); !reflect.DeepEqual(lines, wantLines) {
			if len(lines) != len(wantLines) {
				t.Fatalf("%s: the database makes %d lines, and the lists give %d", when, len(lines), len(wantLines))
			}
			for i := range lines {
				if !reflect.DeepEqual(lines[i], wantLines[i]) {
					t.Fatalf("%s: line %d is %+v from the database, and %+v from the lists", when, i, lines[i], wantLines[i])
				}
			}
		}
		// The devices that wait for each, all of them and the first two,
		// in the order of their IDs.
		ids := make([]string, len(rows))
		waits := map[string][]patchOn{}
		for i, v := range rows {
			ids[i] = v.ID
			var on []patchOn
			for _, d := range v.Devices {
				on = append(on, patchOn{d.ID, d.Name})
			}
			sort.Slice(on, func(a, b int) bool { return on[a].ID < on[b].ID })
			waits[v.ID] = on
		}
		all, err := s.vulnWaiting(ids, 0)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if len(rows) > 0 && !reflect.DeepEqual(all, waits) {
			t.Fatalf("%s: the devices that wait, from the database: %v; from the lists: %v", when, all, waits)
		}
		two, err := s.vulnWaiting(append([]string{"CVE-0000-0000"}, ids...), 2)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		for id, on := range waits {
			if len(on) > 2 {
				on = on[:2]
			}
			if !reflect.DeepEqual(two[id], on) {
				t.Fatalf("%s: the first two devices that wait for %s: %v, want %v", when, id, two[id], on)
			}
		}
		if len(two["CVE-0000-0000"]) != 0 {
			t.Errorf("%s: devices wait for a vulnerability nothing fixes: %v", when, two["CVE-0000-0000"])
		}
		// What waits on each device, and on one there is not.
		for _, d := range flat {
			wantOn, wantName := map[string]bool{}, ""
			for _, v := range rows {
				for _, on := range v.Devices {
					if on.ID == d.ID {
						wantOn[v.ID], wantName = true, d.Name
					}
				}
			}
			on, name, err := s.vulnsOn(d.ID)
			if err != nil || name != wantName || !reflect.DeepEqual(on, wantOn) {
				t.Fatalf("%s: what waits on %s (%s): %v %q %v, want %v %q", when, d.ID, d.Name, on, name, err, wantOn, wantName)
			}
		}
		if on, name, err := s.vulnsOn("no-such-device"); err != nil || len(on) != 0 || name != "" {
			t.Errorf("%s: what waits on a device there is not: %v %q %v", when, on, name, err)
		}
		return got
	}
	now := time.Now()
	if got := agree("with no device", nil); got.Vulns != 0 || len(got.By) != 0 {
		t.Errorf("nothing at all is counted as %+v", got)
	}

	ratings := []string{"low", "moderate", "important", "critical", "", "odd"}
	var devices []*Device
	for n := 0; n < 7; n++ {
		d := &Device{ID: fmt.Sprintf("dddddddddd%02d", n), Name: fmt.Sprintf("host-%d", n), Enrolled: now, LastSeen: now}
		var list []model.Update
		for i := 0; i < 12; i++ {
			if (i+n)%5 == 4 {
				continue // not every device has every update
			}
			u := model.Update{Provider: []string{"apt", "snap", "windows-update"}[i%3], Name: fmt.Sprintf("pkg-%d", i), Current: "1", Target: "2", Security: i%4 != 3, Severity: ratings[(i+n)%len(ratings)]}
			switch i % 6 {
			case 0: // one vulnerability, which other updates fix too
				u.CVEs = []string{"CVE-2026-0001"}
			case 1: // two, one of them shared, one this update's own on this device
				u.CVEs = []string{"CVE-2026-0001", fmt.Sprintf("CVE-2026-1%d%02d", n, i)}
			case 2: // the same one named twice
				u.CVEs = []string{"CVE-2025-0002", "CVE-2025-0002"}
			case 3: // names one and is not marked as a security fix
				u.CVEs = []string{fmt.Sprintf("CVE-2024-%04d", i)}
			case 4: // a security fix, or not, that says nothing of what it fixes
			case 5:
				u.CVEs = []string{"CVE-2023-0005"}
				if n%2 == 0 {
					u.Blocked = "held by the administrator"
				} else {
					u.Target = "" // nothing to install
				}
			}
			list = append(list, u)
		}
		d.Report = &model.Report{Hostname: d.Name, OS: "linux", Providers: []string{"apt"}, Updates: list}
		s.saveDevice(d)
		devices = append(devices, d)
	}
	ended := &Device{ID: "dddddddddd90", Name: "ended", Enrolled: now, Revoked: true,
		Report: &model.Report{Hostname: "ended", OS: "linux", Updates: []model.Update{{Provider: "apt", Name: "gone", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2026-9999"}}}}}
	silent := &Device{ID: "dddddddddd91", Name: "never-reported", Enrolled: now}
	s.saveDevice(ended)
	s.saveDevice(silent)
	devices = append(devices, ended, silent)
	got := agree("with seven devices, one ended and one that never reported", devices)
	if got.Vulns < 10 || got.Devices != 7 || got.Silent == 0 || got.Updates < 20 || len(got.By) != 5 {
		t.Errorf("the lists were meant to have every case in them, and count as %+v", got)
	}

	// A device's list changes: its worst-rated fix of the shared
	// vulnerability goes, and the rating of that vulnerability with it.
	for _, d := range devices[:7] {
		var kept []model.Update
		for _, u := range d.Report.Updates {
			if u.Severity == "critical" && len(u.CVEs) > 0 && u.CVEs[0] == "CVE-2026-0001" {
				continue
			}
			kept = append(kept, u)
		}
		d.Report = &model.Report{Hostname: d.Name, OS: "linux", Providers: []string{"apt"}, Updates: kept}
		s.saveDevice(d)
	}
	after := agree("after the critical fixes of one vulnerability left", devices)
	if reflect.DeepEqual(after, got) {
		t.Error("the lists changed and the count did not")
	}

	// A device's access is ended: what it waited for is counted no more.
	devices[0].Revoked = true
	s.saveDevice(devices[0])
	if last := agree("after a device's access was ended", devices); last.Devices != 6 {
		t.Errorf("six devices are left with a fix waiting, and %d are counted", last.Devices)
	}
}
