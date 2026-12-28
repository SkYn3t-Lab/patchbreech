// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStorePendingCounts proves, on a real server, that the count of
// devices waiting for each update follows everything that can happen to a
// device's list: a first report, an update named twice, one that is held
// back, one that names no version, a changed list, the same list again, an
// ended device, a report from an ended device, a device whose access is
// given back, and a device that is removed. After each, the count is
// compared with one made afresh.
func TestPgLiveStorePendingCounts(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// kept is the fleet's pending updates as "name>version:devices".
	kept := func(after string) string {
		t.Helper()
		if err := s.commit(); err != nil {
			t.Fatalf("%s: %v", after, err)
		}
		var differing int
		if err := s.pool.QueryRow(ctx, pendingDisagree).Scan(&differing); err != nil {
			t.Fatalf("%s: %v", after, err)
		}
		if differing != 0 {
			t.Fatalf("%s: the count the database keeps differs from a fresh one in %d rows", after, differing)
		}
		rows, err := s.pool.Query(ctx, "SELECT name || '>' || available || ':' || devices || CASE WHEN security_fix THEN '!' ELSE '' END FROM pending_updates")
		if err != nil {
			t.Fatalf("%s: %v", after, err)
		}
		var out []string
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatalf("%s: %v", after, err)
			}
			out = append(out, line)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	say := func(after, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n  %s\nwant\n  %s", after, got, want)
		}
	}
	apt := func(name, target string) model.Update {
		return model.Update{Provider: "apt", Name: name, Current: "1", Target: target}
	}
	a := &Device{ID: "bbbbbbbbbbb1", Name: "alpha", Enrolled: time.Now()}
	b := &Device{ID: "bbbbbbbbbbb2", Name: "beta", Enrolled: time.Now()}
	c := &Device{ID: "bbbbbbbbbbb3", Name: "gamma", Enrolled: time.Now()}
	report := func(d *Device, updates ...model.Update) {
		d.Report = &model.Report{Hostname: d.Name, OS: "linux", Updates: updates}
		d.LastSeen = time.Now()
		s.saveDevice(d)
	}
	fix := apt("openssl", "3")
	fix.Security, fix.CVEs, fix.Severity = true, []string{"CVE-2026-0001"}, "important"
	held := apt("kernel", "7")
	held.Blocked = "held by the administrator"
	// alpha names curl twice, has one update that is held back and one
	// that names no version.
	report(a, apt("curl", "2"), apt("curl", "2"), fix, held, apt("mystery", ""))
	report(b, apt("curl", "2"), apt("zlib", "2"))
	report(c, apt("curl", "3"), fix)
	say("after the first reports", kept("first reports"), "curl>2:3 curl>3:1 openssl>3:2! zlib>2:1")

	// What the pages read: every line with what is said of it, and the
	// devices that wait for some of them, all or the first few.
	lines, err := s.pendingLines()
	if err != nil {
		t.Fatal(err)
	}
	var read []string
	for _, l := range lines {
		read = append(read, l.Name+">"+l.Target+" from "+l.Installed+" on "+string(rune('0'+l.Devices))+" "+strings.Join(l.CVEs, ",")+" "+l.Severity)
	}
	sort.Strings(read)
	say("the lines as read", strings.Join(read, "; "), "curl>2 from 1 on 3  ; curl>3 from 1 on 1  ; openssl>3 from 1 on 2 CVE-2026-0001 important; zlib>2 from 1 on 1  ")
	curl, ssl, none := pendingKey{"apt", "curl", "2"}, pendingKey{"apt", "openssl", "3"}, pendingKey{"apt", "kernel", "7"}
	names := func(on []patchOn) string {
		var out []string
		for _, d := range on {
			out = append(out, d.ID[len(d.ID)-1:]+"="+d.Name)
		}
		return strings.Join(out, " ")
	}
	all, err := s.pendingWaiting([]pendingKey{curl, ssl, none}, 0)
	if err != nil {
		t.Fatal(err)
	}
	say("every device waiting for curl 2, in the order of their IDs, one of them twice", names(all[curl]), "1=alpha 1=alpha 2=beta")
	say("every device waiting for the fix", names(all[ssl]), "1=alpha 3=gamma")
	say("the devices waiting for an update that is held back", names(all[none]), "")
	few, err := s.pendingWaiting([]pendingKey{ssl, curl}, 1)
	if err != nil {
		t.Fatal(err)
	}
	say("the first device of each", names(few[ssl])+"; "+names(few[curl]), "1=alpha; 1=alpha")
	if empty, err := s.pendingWaiting(nil, 6); err != nil || len(empty) != 0 {
		t.Errorf("asked about no update: %v, %v", empty, err)
	}

	// A device whose list was let go, as the portal holds every device, is
	// written again for some other change: its list stays as it is here.
	unlist(a)
	a.LastPoll = time.Now()
	s.saveDevice(a)
	say("after a device was written without its list", kept("a device written without its list"), "curl>2:3 curl>3:1 openssl>3:2! zlib>2:1")
	if still, _, err := s.pendingOf(a.ID); err != nil || len(still) != 5 {
		t.Errorf("after a device was written without its list, the list read back has %d updates, want 5 (%v)", len(still), err)
	}

	// beta installs curl and is offered a newer zlib.
	report(b, apt("zlib", "3"))
	say("after a changed list", kept("a changed list"), "curl>2:2 curl>3:1 openssl>3:2! zlib>3:1")

	// The same list again changes nothing.
	report(b, apt("zlib", "3"))
	say("after the same list again", kept("the same list again"), "curl>2:2 curl>3:1 openssl>3:2! zlib>3:1")

	// alpha's access is ended: what it waits for is no longer counted.
	a.Revoked = true
	s.saveDevice(a)
	say("after a device was ended", kept("an ended device"), "curl>3:1 openssl>3:1! zlib>3:1")

	// A report from an ended device is kept and not counted.
	report(a, apt("curl", "2"), fix, apt("bash", "6"))
	say("after a report from an ended device", kept("a report from an ended device"), "curl>3:1 openssl>3:1! zlib>3:1")

	// Its access is given back, and it is counted as it now is.
	a.Revoked = false
	s.saveDevice(a)
	say("after its access was given back", kept("access given back"), "bash>6:1 curl>2:1 curl>3:1 openssl>3:2! zlib>3:1")

	// A held update that is let go is counted, and one that is held is not.
	held.Blocked = ""
	report(c, apt("curl", "3"), fix, held)
	say("after a held update was let go", kept("a held update let go"), "bash>6:1 curl>2:1 curl>3:1 kernel>7:1 openssl>3:2! zlib>3:1")

	// gamma is removed altogether.
	s.drop("devices", c.ID)
	say("after a device was removed", kept("a removed device"), "bash>6:1 curl>2:1 openssl>3:1! zlib>3:1")

	// What Windows Update records about restarting is kept with the
	// update, in the device's list and in the count, and is read back.
	win := model.Update{Provider: "windows-update", Name: "KB5000001", Target: "1", Restart: "always"}
	report(b, apt("zlib", "3"), win)
	say("after a Windows update", kept("a Windows update"), "KB5000001>1:1 bash>6:1 curl>2:1 openssl>3:1! zlib>3:1")
	lines, err = s.pendingLines()
	if err != nil {
		t.Fatal(err)
	}
	recorded := ""
	for _, l := range lines {
		if l.Name == win.Name {
			recorded = l.Restart
		}
	}
	say("what the count says the update records about restarting", recorded, "always")
	back, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	// One device's list read by itself is the one read with everything.
	one, seen, err := s.pendingOf(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 2 || one[0].Name != "zlib" || one[1].Name != win.Name || one[1].Restart != "always" || len(seen) != 0 {
		t.Errorf("one device's list read by itself: %v, first seen for %d of them, where this test gives none", one, len(seen))
	}
	many, _, err := s.pendingOfMany([]string{a.ID, b.ID, "no-such-device"})
	if err != nil {
		t.Fatal(err)
	}
	if len(many) != 2 || len(many[b.ID]) != 2 || many[b.ID][1].Name != win.Name || len(many[a.ID]) == 0 {
		t.Errorf("the lists of two devices read at once: %v", many)
	}
	// Read many at once, a list is the list read by itself, to the letter.
	for _, d := range []*Device{a, b} {
		alone, _, err := s.pendingOf(d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%+v", many[d.ID]) != fmt.Sprintf("%+v", alone) {
			t.Errorf("the list of %s read with others:\n  %+v\nand by itself:\n  %+v", d.Name, many[d.ID], alone)
		}
	}
	// An ID that is no ID, with everything in it that could end an element
	// of the array it travels in, finds nothing and breaks nothing.
	if odd, _, err := s.pendingOfMany([]string{`a","b`, `c\`, `{d}`, `e,f`, b.ID}); err != nil || len(odd) != 1 || len(odd[b.ID]) != 2 {
		t.Errorf("asked for one device among IDs that are none: %v, %v", odd, err)
	}
	if none, _, err := s.pendingOf("no-such-device"); err != nil || len(none) != 0 {
		t.Errorf("the list of a device that is not there: %v, %v", none, err)
	}
	// Everything read back holds counts and no list.
	if d := back.Devices[b.ID]; d == nil || d.Report == nil || !d.Report.Listless || len(d.Report.Updates) != 0 || d.Report.Sum == nil || d.Report.Sum.Unblocked != 2 || d.Seen != nil {
		t.Errorf("read back from the database, the device is held with its list, or without its counts: %+v", d)
	}

	// Nothing pending anywhere leaves nothing listed.
	report(a)
	report(b)
	say("with nothing pending", kept("nothing pending"), "")
}
