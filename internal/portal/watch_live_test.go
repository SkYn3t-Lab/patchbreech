// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
)

// Since when a device could not check, why a policy is not doing its work
// and since when, and what an account asked to be told of are kept by the
// database and read back as they were written; and when the update that
// has waited longest on a device was first seen is worked out again from
// what the database holds.
func TestPgLiveStoreAttention(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.loadListed(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Microsecond)
	first := now.Add(-40 * 24 * time.Hour)
	d := &Device{ID: "cccccccccc02", Name: "half-checked", Enrolled: now, LastSeen: now, UncheckedSince: now.Add(-30 * time.Hour), Seen: map[string]time.Time{},
		Report: &model.Report{Hostname: "half-checked", OS: "linux", Arch: "amd64", Agent: "1", Providers: []string{"apt"}, Errors: map[string]string{"apt": "a source is away"},
			Updates: []model.Update{{Provider: "apt", Name: "openssl", Current: "1", Target: "2"}}}}
	d.remember(first)
	d.Report.Updates = append(d.Report.Updates, model.Update{Provider: "apt", Name: "curl", Current: "1", Target: "2"})
	d.remember(now)
	s.saveDevice(d)
	fine := &Device{ID: "cccccccccc03", Name: "checked", Enrolled: now, LastSeen: now, Report: &model.Report{Hostname: "checked", OS: "linux", Arch: "amd64", Agent: "1", Providers: []string{"apt"}, Updates: []model.Update{}}}
	s.saveDevice(fine)
	j := &Job{ID: "dddddddddd01", Title: "Nightly", Policy: true, When: "recurring", Cron: "0 3 * * *", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "security"}, Tags: []string{"web"},
		Created: now, Trouble: troubleNone, TroubleSince: now.Add(-2 * time.Hour)}
	if err := s.put("jobs", j.ID, j); err != nil {
		t.Fatal(err)
	}
	a := &Account{Name: "ann", Role: "viewer", Email: "ann@example.com", Salt: "s", Hash: "h", Rounds: 1, Created: now,
		Alerts: true, AlertsBase: "https://portal.example", AlertsTold: now.Add(-time.Hour), AlertsProblem: "the mail server was away"}
	if err := s.saveAccounts(map[string]*Account{"ann": a}); err != nil {
		t.Fatal(err)
	}
	if err := s.commit(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var got *stored
	err := s.pool.Tx(ctx, func(tx *postgres.Tx) error {
		var err error
		got, _, err = pgLoad(ctx, deadlined{tx}, eventsHeld)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if back := got.Devices[d.ID]; back == nil || !back.UncheckedSince.Equal(d.UncheckedSince) || !back.Oldest.Equal(first) {
		t.Errorf("the device reads back as not checked since %v and waiting since %v, want %v and %v", back.UncheckedSince, back.Oldest, d.UncheckedSince, first)
	}
	if back := got.Devices[fine.ID]; back == nil || !back.UncheckedSince.IsZero() || !back.Oldest.IsZero() {
		t.Errorf("a device with nothing wrong reads back with %v and %v", back.UncheckedSince, back.Oldest)
	}
	if back := got.Jobs[j.ID]; back == nil || back.Trouble != troubleNone || !back.TroubleSince.Equal(j.TroubleSince) {
		t.Errorf("the policy reads back in trouble as %q since %v", back.Trouble, back.TroubleSince)
	}
	if back := got.Accounts["ann"]; back == nil || !back.Alerts || back.AlertsBase != a.AlertsBase || !back.AlertsTold.Equal(a.AlertsTold) || back.AlertsProblem != a.AlertsProblem {
		t.Errorf("the account reads back as %+v", back)
	}
	// A database from before this step has none of it: every default is
	// "nothing wrong, nobody asked".
	if n := pgLiveCount(t, s, "SELECT count(*) FROM accounts WHERE NOT alerts AND alerts_base = '' AND alerts_told IS NULL AND alerts_problem = ''"); n != 0 {
		t.Errorf("%d accounts read as never having asked, want none: ann asked", n)
	}
}
