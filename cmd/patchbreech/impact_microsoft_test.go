// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// testdata/windows-update-installed.txt is what the scan script printed on
// a Windows 11 machine when asked for its installed updates, which carry
// the same record as pending ones: the machine had nothing pending.

func winCapture(t *testing.T) []Update {
	t.Helper()
	raw, err := os.ReadFile("testdata/windows-update-installed.txt")
	if err != nil {
		t.Fatal(err)
	}
	found := parseWinUpdates(string(raw))
	if len(found) != 15 {
		t.Fatalf("the capture holds 15 updates, read %d", len(found))
	}
	return found
}

// The mark follows Windows Update's own record of an update, not its title.
func TestWindowsRestartFromTheRecord(t *testing.T) {
	want := map[string]struct{ record, before, after string }{
		// The title says "update for windows"; the record says never.
		"Update for Windows Security platform - KB5007651 (Version 10.0.29628.1000)": {"never", impactRestart, impactRoutine},
		// Nothing in the title; the record says always, or that it can ask.
		"PowerShell v7.3.1 (x64)": {"always", impactRoutine, impactRestart},
		"PowerShell v7.6.6 (x64)": {"may", impactRoutine, impactRestart},
		"Windows Malicious Software Removal Tool x64 - v5.145 (KB890830)": {"may", impactRoutine, impactRestart},
		// Title and record agree.
		"2026-09 Security Update (KB5129195) (26200.9457)":                                                                          {"may", impactRestart, impactRestart},
		"Security Intelligence Update for Microsoft Defender Antivirus - KB2267602 (Version 1.459.576.0) - Current Channel (Broad)": {"never", impactRoutine, impactRoutine},
	}
	seen := 0
	t.Logf("%-7s %-8s %-8s %s", "record", "before", "after", "title")
	for _, u := range winCapture(t) {
		old := u
		old.Restart = ""
		before, after := impactOf(old), impactOf(u)
		t.Logf("%-7s %-8s %-8s %s", u.Restart, before.Class(), after.Class(), u.Name)
		if u.Restart == "" {
			t.Errorf("%s: the record's restart behaviour was not read", u.Name)
		}
		if !strings.Contains(after.Reason(), "Windows Update's own record") || strings.Contains(after.Reason(), "title") {
			t.Errorf("%s: the reason does not say it came from the record: %s", u.Name, after.Reason())
		}
		if before.Restart && !strings.Contains(before.Reason(), "read from its title") {
			t.Errorf("%s: a restart read from the title does not say so: %s", u.Name, before.Reason())
		}
		w, ok := want[u.Name]
		if !ok {
			continue
		}
		seen++
		if got := fmt.Sprint(u.Restart, before.Class(), after.Class()); got != fmt.Sprint(w.record, w.before, w.after) {
			t.Errorf("%s: record %q, %q before and %q after; want %q, %q and %q", u.Name, u.Restart, before.Class(), after.Class(), w.record, w.before, w.after)
		}
	}
	if seen != len(want) {
		t.Errorf("found %d of the %d updates the test names in the capture", seen, len(want))
	}
}

// What the capture cannot show, because no update on the machine was in
// that state: lines of the same shape with one field changed by hand.
func TestWindowsRestartOtherRecords(t *testing.T) {
	line := func(behaviour, waiting, title string) Update {
		found := parseWinUpdates("0f2b6ad5-8c1e-4a57-9d3c-5e6f7a8b9c0d\tFalse\tKB5000001\t\t\t" + behaviour + "\t" + waiting + "\t" + title + "\r\n")
		if len(found) != 1 {
			t.Fatalf("a line with behaviour %q was not read", behaviour)
		}
		return found[0]
	}
	// No record: the title decides, and the reason says so.
	u := line("", "False", "2026-09 Cumulative Update for Windows 11 (KB5000001)")
	if got := impactOf(u); u.Restart != "" || got.Class() != impactRestart || !strings.Contains(got.Reason(), "read from its title") {
		t.Errorf("without a record: restart %q, class %q, reason %q", u.Restart, got.Class(), got.Reason())
	}
	// A value this version does not know is no record either.
	if u := line("7", "False", "Some update"); u.Restart != "" {
		t.Errorf("an unknown behaviour was read as %q", u.Restart)
	}
	// Installed and waiting for a restart, whatever its behaviour says.
	u = line("0", "True", "Some update")
	if got := impactOf(u); u.Restart != "pending" || got.Class() != impactRestart || !strings.Contains(got.Reason(), "waits for a restart") {
		t.Errorf("waiting for a restart: restart %q, class %q, reason %q", u.Restart, got.Class(), got.Reason())
	}
	// The record speaks only about the restart: a driver may still need a person.
	u = line("0", "False", "Dell, Inc. - Firmware - 1.31.0")
	if got := impactOf(u); got.Class() != impactHands {
		t.Errorf("firmware whose record says never is %q, want %q: %s", got.Class(), impactHands, got.Reason())
	}
	u = line("1", "False", "Feature update to Windows 11, version 25H2")
	if got := impactOf(u); got.Class() != impactRestartHands {
		t.Errorf("a feature update whose record says always is %q, want %q", got.Class(), impactRestartHands)
	}
	// A record reported for another kind of update changes nothing.
	if got := impactOf(Update{Provider: "apt", Name: "curl", Restart: "always"}); got.Class() != impactRoutine {
		t.Errorf("an apt update with a restart record is %q", got.Class())
	}
	// A report from an agent of a later version may say something new.
	if got := impactOf(Update{Provider: "windows-update", Name: "2026-09 Cumulative Update for Windows 11 (KB5000001)", Restart: "something-new"}); got.Class() != impactRestart || !strings.Contains(got.Reason(), "read from its title") {
		t.Errorf("an unknown record: class %q, reason %q", got.Class(), got.Reason())
	}
}
