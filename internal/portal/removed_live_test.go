// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStoreDeviceRemoved proves, on a real server, what removing a
// device does to the database: its row goes and with it everything it
// reported, its runs go, the devices it looked after go in the same
// statement, the counts of installed software follow, another device is
// untouched, and a device that comes again under the same ID is written
// whole and not skipped as something the database already holds.
func TestPgLiveStoreDeviceRemoved(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.loadListed(); err != nil {
		t.Fatal(err)
	}
	commit := func(after string) {
		t.Helper()
		if err := s.commit(); err != nil {
			t.Fatalf("%s: %v", after, err)
		}
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		return pgLiveCount(t, s, sql, args...)
	}
	now := time.Now().Truncate(time.Microsecond)
	report := func() *model.Report {
		return &model.Report{Hostname: "h", OS: "linux", Arch: "amd64", Agent: "1", Providers: []string{"apt"},
			Updates: []model.Update{{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true, CVEs: []string{"CVE-2026-0001"}}, {Provider: "apt", Name: "zlib", Current: "1", Target: "2"}},
			Asset:   &model.Asset{Maker: "Made Up", Model: "M1", Serial: "S1", Disks: []model.Disk{{Name: "sda", GB: 10}}, Nets: []model.Net{{Name: "eth0", MAC: "02:00:00:00:00:01", Addrs: []string{"198.51.100.1/24"}}}}}
	}
	ended := now.Add(-40 * 24 * time.Hour)
	gone := &Device{ID: "bbbbbbbbbbb1", Name: "gone", Enrolled: now, LastSeen: now, Revoked: true, Ended: ended, Report: report(), Seen: map[string]time.Time{}}
	gone.remember(now)
	child := &Device{ID: "bbbbbbbbbbb2", Name: "child", Parent: gone.ID, Enrolled: now, LastSeen: now, Report: report()}
	stays := &Device{ID: "bbbbbbbbbbb3", Name: "stays", Enrolled: now, LastSeen: now, Report: report()}
	software := []model.Package{{Kind: "apt", Name: "curl", Version: "1"}, {Kind: "apt", Name: "zlib", Version: "1"}}
	for _, d := range []*Device{gone, child, stays} {
		s.saveDevice(d)
		s.saveSoftware(d.ID, software)
	}
	for id, device := range map[string]string{"run-gone-1": gone.ID, "run-gone-2": gone.ID, "run-child": child.ID, "run-stays": stays.ID} {
		s.put("tasks", id, &model.Task{ID: id, JobID: "aaaa01", JobTitle: "a job", DeviceID: device, Created: now, NotAfter: now.Add(time.Hour), State: "done"})
	}
	commit("three devices, their software and four runs")
	if n := count("SELECT count(*) FROM devices"); n != 3 {
		t.Fatalf("%d devices were written", n)
	}
	if n := count("SELECT count(*) FROM devices WHERE id = $1 AND ended = $2", gone.ID, ended.UTC()); n != 1 {
		t.Errorf("the day its access was ended is not kept as %v", ended)
	}
	if n := count("SELECT count(*) FROM devices WHERE ended IS NOT NULL"); n != 1 {
		t.Errorf("%d devices have a day their access was ended, where one was ended", n)
	}

	// The device and the one it looked after are removed, as the portal
	// does it: their runs dropped, then they.
	for _, id := range []string{"run-gone-1", "run-gone-2", "run-child"} {
		s.drop("tasks", id)
	}
	s.drop("devices", child.ID)
	s.drop("devices", gone.ID)
	commit("removing a device and the one it looked after")
	for table, want := range map[string]int{"devices": 1, "device_updates": 2, "device_assets": 1, "device_disks": 1, "device_nets": 1, "device_software": 2, "runs": 1} {
		if n := count("SELECT count(*) FROM " + table); n != want {
			t.Errorf("after the removal the table %s has %d rows, where the device that stays has %d", table, n, want)
		}
	}
	if n := count("SELECT count(*) FROM devices WHERE id = $1", stays.ID); n != 1 {
		t.Errorf("the device that stays is there %d times", n)
	}
	if n := count(softwareDisagree); n != 0 {
		t.Errorf("the counts of installed software differ from a fresh count in %d rows after the removal", n)
	}
	if n := count("SELECT coalesce(sum(devices), 0) FROM software_versions"); n != 2 {
		t.Errorf("the counts by version add up to %d installs, where the one device left has 2", n)
	}

	// A run of a removed device that memory did not hold goes too: a run
	// names its device, and the device could not go while one did.
	again := &Device{ID: "bbbbbbbbbbb4", Name: "again", Enrolled: now, LastSeen: now, Report: report()}
	s.saveDevice(again)
	s.put("tasks", "run-again", &model.Task{ID: "run-again", JobID: "aaaa01", JobTitle: "a job", DeviceID: again.ID, Created: now, NotAfter: now.Add(time.Hour), State: "done"})
	commit("a fourth device with a run")
	s.drop("devices", again.ID)
	commit("removing a device whose run was not dropped first")
	if n := count("SELECT count(*) FROM runs WHERE device_id = $1", again.ID); n != 0 {
		t.Errorf("%d runs of a removed device are left", n)
	}

	// The same device comes again, reporting what it reported before. What
	// the store knew of it was forgotten, so all of it is written.
	back := &Device{ID: gone.ID, Name: "gone", Enrolled: now, LastSeen: now, Report: report()}
	s.saveDevice(back)
	s.saveSoftware(back.ID, software)
	commit("the removed device coming again under its ID")
	for table, want := range map[string]int{"device_updates": 2, "device_assets": 1, "device_disks": 1, "device_nets": 1, "device_software": 2} {
		if n := count("SELECT count(*) FROM "+table+" WHERE device_id = $1", back.ID); n != want {
			t.Errorf("come again, the device has %d rows in %s, where it reported %d", n, table, want)
		}
	}
	if n := count("SELECT count(*) FROM devices WHERE id = $1 AND NOT revoked AND ended IS NULL", back.ID); n != 1 {
		t.Errorf("come again, the device is not as it was written")
	}
	if n := count(softwareDisagree); n != 0 {
		t.Errorf("the counts of installed software differ from a fresh count in %d rows after it came again", n)
	}

	// Removed and written again in one change, it is there.
	s.drop("devices", back.ID)
	s.saveDevice(back)
	commit("a device removed and written in one change")
	if n := count("SELECT count(*) FROM devices WHERE id = $1", back.ID); n != 1 {
		t.Errorf("removed and written again in one change, the device is there %d times", n)
	}

	// Read back, the store gives the devices that are left, and the one
	// that stays has all it reported.
	all, err := s.loadListed()
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Devices) != 2 || all.Devices[stays.ID] == nil || all.Devices[back.ID] == nil {
		t.Fatalf("read back there are %d devices", len(all.Devices))
	}
	if d := all.Devices[stays.ID]; d.Report == nil || len(d.Report.Updates) != 2 || d.Report.Asset == nil {
		t.Errorf("the device that stays lost some of what it reported")
	}
}
