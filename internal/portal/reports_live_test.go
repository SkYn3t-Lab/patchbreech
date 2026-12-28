// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"testing"
	"time"
)

// TestPgLiveStoreReportResults proves, on a real server, what happens to
// what a scheduled report made: it is kept packed and read back whole, only
// the newest few of a report stay, by when each was made and not by when
// it was written, one made at the same moment replaces the one there,
// removing a report removes all of it, nothing is kept for an account that
// is not there, and all of it goes with the account.
func TestPgLiveStoreReportResults(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Microsecond)
	accounts := map[string]*Account{
		"ann": {Name: "ann", Role: "admin", Salt: "00", Hash: "11", Rounds: 1, Created: now,
			Reports: []Scheduled{{ID: "aaaaaaaaaaaa", Name: "Weekly", Page: "/patches", Query: "impact=routine", Every: "week", Weekday: 1, Hour: 6, Keep: 3, Created: now, Last: now, Problem: "none"},
				{ID: "bbbbbbbbbbbb", Name: "Monthly", Page: "/", Every: "month", Day: 28, Hour: 23, Keep: 2, Off: true, Created: now}}},
		"bob": {Name: "bob", Role: "viewer", Salt: "00", Hash: "11", Rounds: 1, Created: now,
			Reports: []Scheduled{{ID: "cccccccccccc", Name: "Daily", Page: "/activity", Every: "day", Hour: 0, Keep: 1, Created: now}}},
	}
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	must("the accounts", s.saveAccounts(accounts))
	must("the accounts", s.commit())
	back, err := s.load()
	must("reading back", err)
	same(t, "the reports of an account, read back", back.Accounts["ann"].Reports, accounts["ann"].Reports)
	same(t, "the reports of the other", back.Accounts["bob"].Reports, accounts["bob"].Reports)

	sheet := func(n int) []byte { return bytes.Repeat([]byte{0x1f, 0x8b, 0x00, 0xff, byte(n)}, 50+n) }
	save := func(report, account string, minutes, lines, keep int) {
		t.Helper()
		must("keeping a result", s.saveReportResult(reportResult{Report: report, Account: account, Made: now.Add(time.Duration(minutes) * time.Minute), Lines: lines, Size: len(sheet(lines)), Gz: sheet(lines)}, keep))
		must("keeping a result", s.commit())
	}
	list := func(report string) []reportResult {
		t.Helper()
		all, err := s.reportResults([]string{report})
		must("listing", err)
		return all[report]
	}
	// Written out of order: the newest three by when they were made stay.
	for _, minutes := range []int{-30, -10, -40, -20, -50} {
		save("aaaaaaaaaaaa", "ann", minutes, -minutes, 3)
	}
	got := list("aaaaaaaaaaaa")
	if len(got) != 3 || got[0].Lines != 10 || got[1].Lines != 20 || got[2].Lines != 30 || got[0].Account != "ann" || len(got[0].Gz) != 0 {
		t.Fatalf("of five results a report that keeps three has: %+v", got)
	}
	for _, r := range got {
		packed, err := s.reportResult("aaaaaaaaaaaa", r.Made)
		if err != nil || !bytes.Equal(packed, sheet(r.Lines)) || r.Size != len(packed) {
			t.Errorf("the spreadsheet made at %s was not read back as it was kept: %d bytes, %v", r.Made, len(packed), err)
		}
	}
	// One made at the same moment replaces the one there.
	save("aaaaaaaaaaaa", "ann", -10, 77, 3)
	if got := list("aaaaaaaaaaaa"); len(got) != 3 || got[0].Lines != 77 {
		t.Errorf("a result made at the moment of another: %+v", got)
	}
	if _, err := s.reportResult("aaaaaaaaaaaa", now.Add(-50*time.Minute)); err == nil {
		t.Error("a result that was not kept can still be read")
	}
	// Another report's results are its own.
	save("cccccccccccc", "bob", -5, 5, 1)
	save("cccccccccccc", "bob", -4, 4, 1)
	if got := list("cccccccccccc"); len(got) != 1 || got[0].Lines != 4 || len(list("aaaaaaaaaaaa")) != 3 {
		t.Errorf("a report that keeps one has: %+v", got)
	}
	// Nothing is kept for an account that is not there.
	save("dddddddddddd", "nobody", -1, 1, 3)
	if got := list("dddddddddddd"); len(got) != 0 {
		t.Errorf("a result of an account that is not there was kept: %+v", got)
	}
	// Removing a report removes what it made, and a result written in the
	// same change as the removal is not kept either.
	must("dropping", s.dropReportResults("aaaaaaaaaaaa"))
	must("a result beside the removal", s.saveReportResult(reportResult{Report: "aaaaaaaaaaaa", Account: "ann", Made: now, Lines: 1, Size: 5, Gz: sheet(1)}, 3))
	must("dropping", s.commit())
	if got := list("aaaaaaaaaaaa"); len(got) != 0 || len(list("cccccccccccc")) != 1 {
		t.Errorf("after a report was removed it still has: %+v", got)
	}
	// What a report made goes with its account.
	delete(accounts, "bob")
	must("removing an account", s.saveAccounts(accounts))
	must("removing an account", s.commit())
	if n := pgLiveCount(t, s, "SELECT (SELECT count(*) FROM report_results) * 10 + (SELECT count(*) FROM reports)"); n != 2 {
		t.Errorf("after the account went, there are %d results and %d reports, and should be none and the other account's two", n/10, n%10)
	}
}
