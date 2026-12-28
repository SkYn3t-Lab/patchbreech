// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStoreUnfinishedPackage proves, on a real server, that the mark
// of a package whose installation did not finish is kept with the device's
// list and read back by both ways the list is read; that an update beside
// it has none; that the database's own count of the devices that wait for
// each update does not take the package for an update; and that a list
// written before the mark existed reads back with none.
func TestPgLiveStoreUnfinishedPackage(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.loadListed(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Microsecond)
	why := "dpkg has this package as half-configured: its installation did not finish. On the machine: dpkg --configure -a, and read what it prints"
	d := &Device{ID: "cccccccccc01", Name: "half-done", Enrolled: now, LastSeen: now, Seen: map[string]time.Time{}, Report: &model.Report{Hostname: "half-done", OS: "linux", Arch: "amd64", Agent: "1", Providers: []string{"apt"},
		Updates: []model.Update{
			{Provider: "apt", Name: "curl", Current: "1", Target: "2"},
			{Provider: "apt", Name: "web-server", Current: "2.4", Blocked: why, Unfinished: true},
			{Provider: "apt", Name: "web-server", Current: "2.4", Target: "2.5"},
		}}}
	d.remember(now)
	s.saveDevice(d)
	if err := s.commit(); err != nil {
		t.Fatalf("a device with such a package: %v", err)
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		return pgLiveCount(t, s, sql, args...)
	}
	if n := count("SELECT count(*) FROM device_updates WHERE device_id = $1", d.ID); n != 3 {
		t.Fatalf("%d entries were written, want 3", n)
	}
	if n := count("SELECT count(*) FROM device_updates WHERE unfinished AND name = 'web-server' AND available = '' AND blocked = $1", why); n != 1 {
		t.Errorf("%d rows carry the mark with the package's reason, want 1", n)
	}
	if n := count("SELECT count(*) FROM device_updates WHERE NOT unfinished"); n != 2 {
		t.Errorf("%d rows are without the mark, want the 2 updates", n)
	}
	// The database counts the devices that wait for each update itself:
	// the two updates, and nothing for the package.
	if n := count("SELECT count(*) FROM pending_updates"); n != 2 {
		t.Errorf("the database counts %d updates that devices wait for, want 2", n)
	}
	if n := count("SELECT count(*) FROM pending_updates WHERE available = ''"); n != 0 {
		t.Errorf("the package is among the updates devices wait for")
	}

	marks := func(list []model.Update) string {
		out := ""
		for _, u := range list {
			if u.Unfinished {
				out += u.Name + "=" + u.Target + "!"
			} else {
				out += u.Name + "=" + u.Target + " "
			}
		}
		return out
	}
	const want = "curl=2 web-server=!web-server=2.5 "
	one, _, err := s.pendingOf(d.ID)
	if err != nil || marks(one) != want {
		t.Errorf("the list read for one device: %q, %v; want %q", marks(one), err, want)
	}
	several, _, err := s.pendingOfMany([]string{d.ID})
	if err != nil || marks(several[d.ID]) != want {
		t.Errorf("the list read for several devices: %q, %v; want %q", marks(several[d.ID]), err, want)
	}

	// A list from before the mark existed is rows with nothing said of it,
	// which the step that added the column made false.
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO device_updates (device_id, seq, provider, name, installed, available, security_fix, cves, severity, blocked, restart, takes)
VALUES ($1, 99, 'apt', 'older', '1', '', false, '{}', '', 'held by hand', '', '')`, d.ID); err != nil {
		t.Fatalf("a row as an earlier portal wrote it: %v", err)
	}
	one, _, err = s.pendingOf(d.ID)
	if err != nil || len(one) != 4 || one[3].Name != "older" || one[3].Unfinished {
		t.Errorf("a row written without the mark reads back as %+v, %v", one, err)
	}
}
