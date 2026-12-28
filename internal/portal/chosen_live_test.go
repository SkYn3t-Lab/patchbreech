// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStoreChosenCount holds the database's count of what a policy
// would install to what choosing from each device's list gives
// (Selection.pick, with Device.young for a policy that waits), on a real
// server, for choices of every shape over devices whose lists have every
// kind of update in them: one that can be installed, one held back, one
// that names no version, security fixes, updates that restart, new major
// versions, names in capitals, names with a slash, and updates first seen
// long ago, lately and never noted.
func TestPgLiveStoreChosenCount(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old, lately := now.Add(-30*24*time.Hour), now.Add(-36*time.Hour)
	names := []string{"curl", "libcurl4", "libc6", "LibreOffice", "openssl", "linux-image-generic", "postgresql-16", "library/nginx", "KB5000001", "a.b+c"}
	var devices []*Device
	for n := 0; n < 6; n++ {
		d := &Device{ID: fmt.Sprintf("cccccccccc%02d", n), Name: fmt.Sprintf("host-%d", n), Enrolled: now, LastSeen: now, Seen: map[string]time.Time{}}
		var list []model.Update
		for i, name := range names {
			if (i+n)%4 == 3 {
				continue // not every device has every update
			}
			kind := []string{"apt", "snap", "container", "windows-update"}[(i+n)%4]
			u := model.Update{Provider: kind, Name: name, Current: "1.0", Target: "1.1", Security: (i+n)%3 == 0}
			switch (i * (n + 1)) % 5 {
			case 1:
				u.Current, u.Target = "1.9", "2.0"
			case 2:
				u.Restart = "always"
			case 3:
				u.Blocked = "held by the administrator"
			case 4:
				if n%2 == 0 {
					u.Target = ""
				}
			}
			list = append(list, u)
			// First seen long ago, lately, or never noted.
			switch (i + 2*n) % 3 {
			case 0:
				d.Seen[seenKey(u)] = old
			case 1:
				d.Seen[seenKey(u)] = lately
			}
		}
		d.Report = &model.Report{Hostname: d.Name, OS: "linux", Providers: []string{"apt"}, Updates: list}
		s.saveDevice(d)
		devices = append(devices, d)
	}
	ended := &Device{ID: "cccccccccc99", Name: "ended", Enrolled: now, Revoked: true,
		Report: &model.Report{Hostname: "ended", OS: "linux", Updates: []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2"}}}}
	s.saveDevice(ended)
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range devices {
		ids = append(ids, d.ID)
	}
	// What choosing from the lists gives, for the devices asked about.
	picked := func(sel model.Selection, days int, of []*Device) (int, int) {
		on, all := 0, 0
		for _, d := range of {
			one := sel
			one.Young = d.young(days, now)
			if chosen, _, _ := one.Pick(d.Report.Updates); len(chosen) > 0 {
				on++
				all += len(chosen)
			}
		}
		return on, all
	}
	tried, some := 0, 0
	for _, mode := range []string{"all", "security", "match", "manual", "none"} {
		for _, only := range []string{"", "routine", "no-hands"} {
			for _, kinds := range [][]string{nil, {"apt"}, {"snap", "container"}} {
				for _, exclude := range [][]string{nil, {"lib*"}, {"LIBRE*", "*ssl"}, {"library/*"}, {"?url"}} {
					for _, days := range []int{0, 3, 60} {
						sel := model.Selection{Mode: mode, Only: only, Providers: kinds, Exclude: exclude}
						switch mode {
						case "match":
							sel.Match = []string{"lib*", "*", "L*", "a.b+c", "*/*", "?url"}[tried%6]
						case "manual":
							sel.Items = []model.Item{{Provider: "apt", Name: "curl"}, {Provider: "snap", Name: "curl"}, {Provider: "container", Name: "library/nginx"}, {Provider: "apt", Name: "openssl"}, {Provider: "windows-update", Name: "KB5000001"}}
						}
						got1, got2, err := s.chosenCount(sel, days, now, ids)
						if err != nil {
							t.Fatalf("%+v waiting %d days: %v", sel, days, err)
						}
						want1, want2 := picked(sel, days, devices)
						if got1 != want1 || got2 != want2 {
							t.Fatalf("%+v waiting %d days: the database counts %d updates on %d devices, and choosing from the lists gives %d on %d", sel, days, got2, got1, want2, want1)
						}
						tried++
						if want2 > 0 {
							some++
						}
					}
				}
			}
		}
	}
	if tried < 600 || some < 100 {
		t.Fatalf("%d choices were tried, and %d of them chose anything", tried, some)
	}
	// Asked about some devices, it counts those and no others; an ended
	// device's updates are counted when it is asked about by ID, as its
	// list would be if it were chosen from.
	one, all, err := s.chosenCount(model.Selection{Mode: "all"}, 0, now, ids[:2])
	if w1, w2 := picked(model.Selection{Mode: "all"}, 0, devices[:2]); err != nil || one != w1 || all != w2 {
		t.Errorf("asked about two devices: %d updates on %d devices (%v), want %d on %d", all, one, err, w2, w1)
	}
	if n, _, err := s.chosenCount(model.Selection{Mode: "all"}, 0, now, nil); err != nil || n != 0 {
		t.Errorf("asked about no device: %d (%v)", n, err)
	}
	if _, _, err := s.chosenCount(model.Selection{Mode: "match", Match: "lib[ab]*"}, 0, now, ids); !errors.Is(err, errNotInSQL) {
		t.Errorf("a pattern with a class was not refused: %v", err)
	}

	// Lists that were here before what installing takes was kept beside
	// an update have none, and a store that starts writes it.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := s.pool.Exec(ctx, "UPDATE device_updates SET takes = ''"); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.chosenCount(model.Selection{Mode: "all", Only: "routine"}, 0, now, ids); n != 0 {
		t.Fatalf("with nothing written beside any update, %d devices are counted for a choice by what installing takes", n)
	}
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	got1, got2, err := s.chosenCount(model.Selection{Mode: "all", Only: "routine"}, 0, now, ids)
	if w1, w2 := picked(model.Selection{Mode: "all", Only: "routine"}, 0, devices); err != nil || got1 != w1 || got2 != w2 || w2 == 0 {
		t.Errorf("after a start: %d updates on %d devices (%v), want %d on %d", got2, got1, err, w2, w1)
	}
}
