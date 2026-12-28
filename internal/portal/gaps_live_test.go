// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// TestPgLiveStoreGaps holds what the database says nothing installs to
// what working it out from each device's list gives (gapsIn, which is
// gapOf for every update), on a real server: for policies of every shape,
// alone and two together with devices in one, both or neither, over lists
// with every kind of update in them. It holds the devices of every line to
// the same, and an ended device out of both.
func TestPgLiveStoreGaps(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	old, lately := now.Add(-30*24*time.Hour), now.Add(-36*time.Hour)
	names := []string{"curl", "libcurl4", "libc6", "LibreOffice", "openssl", "linux-image-generic", "postgresql-16", "library/nginx", "KB5000001", "a.b+c"}
	var held []Device
	var ids []string
	files := map[string][]model.Package{}
	for n := 0; n < 6; n++ {
		d := &Device{ID: fmt.Sprintf("dddddddddd%02d", n), Name: fmt.Sprintf("host-%d", n), Enrolled: now, LastSeen: now, Seen: map[string]time.Time{}}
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
				// Two devices word it differently: the line has one of them.
				u.Blocked = fmt.Sprintf("held by the administrator of host-%d", n%2)
			case 4:
				if n%2 == 0 {
					u.Target = ""
				}
			}
			list = append(list, u)
			switch (i + 2*n) % 3 {
			case 0:
				d.Seen[seenKey(u)] = old.Add(time.Duration(n) * time.Hour)
			case 1:
				d.Seen[seenKey(u)] = lately
			}
		}
		// One device names an update twice, and has a package whose
		// installation did not finish.
		if n == 2 {
			list = append(list, list[0], model.Update{Provider: "apt", Name: "half", Blocked: "half-installed", Unfinished: true})
		}
		d.Report = &model.Report{Hostname: d.Name, OS: "linux", Providers: []string{"apt"}, Updates: list}
		s.saveDevice(d)
		// Every other device has things no package manager knows of: one
		// that the others have too, and one of its own.
		if n%2 == 0 {
			own := fmt.Sprintf("/opt/own-%d", n)
			s.saveSoftware(d.ID, []model.Package{{Kind: updates.KindFile, Name: "/usr/local/bin/handmade", Version: "changed 2026-01-02"},
				{Kind: "apt", Name: "curl", Version: "8.5"}, {Kind: updates.KindFile, Name: own, Version: "changed 2026-01-03"},
				{Kind: "windows", Name: "Example Terminal", Version: "1.25"}, {Kind: "windows", Name: "Acme Backup Agent", Version: "4.2.0", NoSource: true}})
			files[d.ID] = []model.Package{{Kind: updates.KindFile, Name: "/usr/local/bin/handmade"}, {Kind: updates.KindFile, Name: own}, {Kind: "windows", Name: "Acme Backup Agent"}}
		}
		held = append(held, *d)
		ids = append(ids, d.ID)
	}
	ended := &Device{ID: "dddddddddd99", Name: "ended", Enrolled: now, Revoked: true,
		Report: &model.Report{Hostname: "ended", OS: "linux", Updates: []model.Update{{Provider: "apt", Name: "only-on-the-ended", Current: "1", Target: "2"}}}}
	s.saveDevice(ended)
	s.saveSoftware(ended.ID, []model.Package{{Kind: updates.KindFile, Name: "/opt/only-on-the-ended", Version: "changed 2026-01-04"}})
	files[ended.ID] = []model.Package{{Kind: updates.KindFile, Name: "/opt/only-on-the-ended"}}
	held = append(held, *ended)
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}

	said := func(set *gapSet) []string {
		var out []string
		for _, l := range set.Lines {
			since := int64(0)
			if !l.Since.IsZero() {
				since = l.Since.Unix()
			}
			out = append(out, fmt.Sprintf("%s|%s|%s|%s|%q|%v|%d|%d", l.Reason, l.Provider, l.Name, l.Target, l.Blocked, l.Security, l.Devices, since))
		}
		return out
	}
	var shapes []model.Selection
	for _, mode := range []string{"all", "security", "match", "manual", "none"} {
		for _, only := range []string{"", "routine", "no-hands"} {
			for _, kinds := range [][]string{nil, {"apt"}, {"snap", "container"}} {
				for _, exclude := range [][]string{nil, {"lib*"}, {"LIBRE*", "*ssl"}} {
					sel := model.Selection{Mode: mode, Only: only, Providers: kinds, Exclude: exclude}
					switch mode {
					case "match":
						sel.Match = []string{"lib*", "*", "L*", "a.b+c", "*/*", "?url"}[len(shapes)%6]
					case "manual":
						sel.Items = []model.Item{{Provider: "apt", Name: "curl"}, {Provider: "snap", Name: "curl"}, {Provider: "container", Name: "library/nginx"}, {Provider: "apt", Name: "openssl"}, {Provider: "windows-update", Name: "KB5000001"}}
					}
					shapes = append(shapes, sel)
				}
			}
		}
	}
	tried, lines, byReason := 0, 0, map[string]int{}
	try := func(covers []cover) {
		t.Helper()
		got, err := s.gapLines(covers, now)
		if err != nil {
			t.Fatalf("%+v: %v", covers, err)
		}
		want := gapsIn(held, eachAsHeld, covers, files)
		if g, w := said(got), said(want); !reflect.DeepEqual(g, w) || got.Devices != want.Devices || !reflect.DeepEqual(got.Reasons, want.Reasons) {
			// Only what differs, and on one line: a whole answer is long.
			only := func(a, b []string) []string {
				var out []string
				for _, x := range a {
					if !slices.Contains(b, x) {
						out = append(out, x)
					}
				}
				return out
			}
			t.Fatalf("%+v: the database says, on %d devices of %d lines %v, what the lists do not: %q; and the lists give, on %d devices of %d lines %v, what the database does not: %q",
				covers, got.Devices, len(g), got.Reasons, only(g, w), want.Devices, len(w), want.Reasons, only(w, g))
		}
		tried++
		lines += len(want.Lines)
		for reason, n := range want.Reasons {
			byReason[reason] += n
		}
		// The devices of a few lines each time, which is every line often.
		for i, l := range want.Lines {
			if (i+tried)%7 != 0 {
				continue
			}
			on, err := s.gapDevices(covers, now, l.gapKey)
			if err != nil {
				t.Fatal(err)
			}
			wanted := append([]string{}, want.on[l.gapKey]...)
			sort.Strings(wanted)
			if !reflect.DeepEqual(on, wanted) {
				t.Fatalf("%+v: the devices of %+v are %v by the database and %v by the lists", covers, l.gapKey, on, wanted)
			}
		}
	}
	try(nil)
	for i, sel := range shapes {
		// One policy over four devices, and the ended one, which it may
		// name and which counts for nothing.
		try([]cover{{Title: "one", IDs: append(append([]string{}, ids[:4]...), ended.ID), Select: sel}})
		// Two policies that share two devices and leave one device out.
		other := shapes[(i*7+3)%len(shapes)]
		try([]cover{{Title: "one", IDs: ids[:3], Select: sel}, {Title: "two", IDs: ids[1:5], Select: other}, {Title: "covers nothing", Select: model.Selection{Mode: "all"}}})
	}
	if tried < 250 || lines < 2000 || byReason[gapNoPolicy] == 0 || byReason[gapPassed] == 0 || byReason[gapCannot] == 0 || byReason[gapUnknown] != 5*tried {
		t.Fatalf("%d sets of policies were tried, with %d lines in all, by reason %v", tried, lines, byReason)
	}
	// What the lists are given of files is what the database has of them.
	if got, err := s.looseFiles(); err != nil || !reflect.DeepEqual(got, files) {
		t.Errorf("what no package manager knows of: %v, %v, want %v", got, err, files)
	}
	// A policy that chooses by a pattern a query cannot repeat is not tried.
	if _, err := s.gapLines([]cover{{Title: "classes", IDs: ids, Select: model.Selection{Mode: "match", Match: "[a-c]*"}}}, now); !errors.Is(err, errNotInSQL) {
		t.Errorf("a pattern with a class of characters: %v", err)
	}
}
