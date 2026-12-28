// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"math"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStoreFixes holds the table of patching times to what happened, on
// a real server: a fix opens with the first report that names it, a newer
// version does not begin its wait anew, one a failed scan does not name is
// not taken for installed, and each cell counts what is in time, late and
// held by the deadlines of its devices.
func TestPgLiveStoreFixes(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	ago := func(days int) time.Time { return now.Add(-time.Duration(days) * 24 * time.Hour) }
	web := &Device{ID: "eeeeeeeeee01", Name: "web", Enrolled: ago(60), LastSeen: now}
	box := &Device{ID: "eeeeeeeeee02", Name: "box", Enrolled: ago(60), LastSeen: now}
	// A report of the past: what it names was first seen then.
	report := func(d *Device, seen time.Time, failed map[string]string, list ...model.Update) {
		t.Helper()
		was := d.Seen
		d.Seen = map[string]time.Time{}
		for _, u := range list {
			at, ok := was[seenKey(u)]
			if !ok {
				at = seen
			}
			d.Seen[seenKey(u)] = at
		}
		d.Report = &model.Report{Hostname: d.Name, OS: "linux", Providers: []string{"apt", "snap"}, Updates: list, Errors: failed}
		s.saveDevice(d)
		if err := s.commit(); err != nil {
			t.Fatal(err)
		}
	}
	fix := func(kind, name, target, severity string, cves ...string) model.Update {
		return model.Update{Provider: kind, Name: name, Current: "1", Target: target, Security: true, Severity: severity, CVEs: cves}
	}
	openssl, curl := fix("apt", "openssl", "3.1", "critical", "CVE-2026-0001"), fix("apt", "curl", "8.6", "high", "CVE-2026-0002")
	lxd := fix("snap", "lxd", "6.2", "high", "CVE-2026-0003")
	plain := model.Update{Provider: "apt", Name: "bash", Current: "5", Target: "6"}
	report(web, ago(20), nil, openssl, curl, lxd, plain)
	report(box, ago(3), nil, openssl)
	// Ten days on, a newer openssl is out and curl is in; the snaps could
	// not be asked, so lxd is not said to be in.
	newer := openssl
	newer.Target = "3.2"
	report(web, ago(10), map[string]string{"snap": "no answer"}, newer, plain)

	care := []careFor{{Device: web.ID, Importance: "high", Deadlines: Deadlines{Exploited: 7, Critical: 14, High: 30}},
		{Device: box.ID, Importance: "low", Deadlines: Deadlines{Critical: 14}}}
	table := func(known ...string) fixTimes {
		t.Helper()
		cells, err := s.fixTable(care, known, ago(90), now)
		if err != nil {
			t.Fatal(err)
		}
		return fixTimes{Cells: cells}
	}
	if cells, err := s.fixTable(nil, nil, ago(90), now); err != nil || len(cells) != 0 {
		t.Errorf("a portal with no devices: %v %v", cells, err)
	}
	got := table()
	if c := got.cell("critical", "high"); c.Open != 1 || c.Late != 1 || c.Fixed != 0 || c.Due != 1 || c.InTime != 0 || c.Held != 0 {
		t.Errorf("openssl on web, twenty days old whatever its version: %+v", c)
	}
	if c := got.cell("high", "high"); c.Open != 1 || c.Late != 0 || c.Fixed != 1 || c.Due != 1 || c.InTime != 1 || math.Abs(c.Mean-20) > 0.1 || math.Abs(c.Median-20) > 0.1 {
		t.Errorf("curl in after twenty days and lxd still waiting: %+v", c)
	}
	if c := got.cell("critical", "low"); c.Open != 1 || c.Late != 0 || c.Due != 0 || c.Share() != -1 {
		t.Errorf("openssl on box, three days old: %+v", c)
	}
	// Known to be exploited, it is that before it is anything else.
	if c := table("CVE-2026-0003").cell("exploited", "high"); c.Open != 1 || c.Late != 1 {
		t.Errorf("lxd, once attackers are known to use it: %+v", c)
	}
	// The snaps answer again and name nothing: lxd is in, though the list
	// itself has not changed.
	report(web, ago(10), nil, newer, plain)
	if c := table().cell("high", "high"); c.Open != 0 || c.Fixed != 2 {
		t.Errorf("lxd, once its scan worked again: %+v", c)
	}
	// Held, it is late all the same, and said to be held.
	held := newer
	held.Blocked = model.HeldMark + ": waits for the vendor"
	report(web, ago(10), nil, held, plain)
	if c := table().cell("critical", "high"); c.Late != 1 || c.Held != 1 {
		t.Errorf("openssl held: %+v", c)
	}
	// A device that is not asked about is not counted, nor one that is gone.
	care = care[1:]
	if c := table().cell("critical", "high"); c.Open != 0 {
		t.Errorf("a device that was not asked about: %+v", c)
	}
	s.drop("devices", box.ID)
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	if got := table(); len(got.Cells) != 0 {
		t.Errorf("a device that is gone: %+v", got.Cells)
	}
}
