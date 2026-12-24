// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// What is pending for the people of a machine is one list: an update is
// offered while somebody has it for whom it was not accepted, and one that
// is held for everybody who has it says whose sign-in it waits for.
func TestWhatIsPendingForPeopleIsOfferedUntilItIsAccepted(t *testing.T) {
	const ana, ben, cho = "S-1-5-21-1-1001", "S-1-5-21-1-1002", "S-1-5-21-1-1003"
	known := map[string]personAt{
		ana: {personRead{Name: `ACME-PC\ana`, Updates: []Update{
			{Provider: "winget-user", Name: "Acme.Editor", Current: "1.0", Target: "1.2"},
			{Provider: "winget-user", Name: "Acme.Player", Current: "3.0", Target: "3.1"},
		}}, time.Now()},
		ben: {personRead{Name: `ACME-PC\ben`, Updates: []Update{
			{Provider: "winget-user", Name: "Acme.Editor", Current: "0.9", Target: "1.2"},
			{Provider: "winget-user", Name: "Acme.Notes", Current: "2.0", Target: "2.5"},
		}}, time.Now()},
		cho: {personRead{Name: `ACME-PC\cho`, Updates: []Update{
			{Provider: "winget-user", Name: "Acme.Notes", Current: "2.1", Target: "2.5"},
		}}, time.Now()},
	}
	list := func(held ...string) map[string]Update {
		h := map[string]heldUpdate{}
		for _, key := range held {
			h[key] = heldUpdate{}
		}
		by := map[string]Update{}
		got := peopleUpdates(known, h)
		for i, u := range got {
			by[u.Name] = u
			if i > 0 && got[i-1].Name >= u.Name {
				t.Errorf("the list is not in order: %s before %s", got[i-1].Name, u.Name)
			}
		}
		if len(got) != 3 || len(by) != 3 {
			t.Fatalf("got %d updates, want 3, one for each program: %+v", len(got), got)
		}
		return by
	}

	for name, u := range list() {
		if u.Blocked != "" || u.Restart != "" {
			t.Errorf("%s was accepted by nobody and is not offered: %+v", name, u)
		}
	}
	// Held for Ana alone, the editor is still offered, for Ben.
	by := list(heldKey(ana, "Acme.Editor"), heldKey(ben, "Acme.Notes"), heldKey(cho, "Acme.Notes"))
	if u := by["Acme.Editor"]; u.Blocked != "" || u.Current != "0.9" {
		t.Errorf("an update that somebody still needs is not offered at their version: %+v", u)
	}
	// Held for both who have them, the notes wait for a sign-in.
	notes := by["Acme.Notes"]
	for _, want := range []string{`ACME-PC\ben`, `ACME-PC\cho`, "signs in"} {
		if !strings.Contains(notes.Blocked, want) {
			t.Errorf("why Acme.Notes waits does not say %q: %q", want, notes.Blocked)
		}
	}
	if len(notes.Blocked) > blockedMost {
		t.Errorf("why an update waits is %d characters, and a portal keeps %d", len(notes.Blocked), blockedMost)
	}
	// A job that asked for it takes it as accepted, and does not fail.
	done, left := settledAfter([]Update{{Provider: "winget-user", Name: "Acme.Notes", Current: "2.0", Target: "2.5"}}, []Update{notes})
	if len(left) != 0 || len(done) != 1 || done[0].Detail != waitsForSignIn {
		t.Errorf("an update held for a sign-in ended a job as %+v, left %+v", done, left)
	}
}

// What is held is due when its person signs in, and for nobody else.
func TestHeldUpdatesAreDueWhenTheirPersonSignsIn(t *testing.T) {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	held := map[string]heldUpdate{
		"a": {SID: "S-1", Name: "Acme.Notes"},
		"b": {SID: "S-1", Name: "Acme.Editor", Tries: 1, Tried: now.Add(-time.Minute)},
		"c": {SID: "S-2", Name: "Acme.Notes"},
	}
	ana, ben := person{SID: "S-1", Name: "ana"}, person{SID: "S-2", Name: "ben"}
	if due := dueHeld(held, []person{ana, ben}, now); len(due) != 0 {
		t.Errorf("something is due with nobody signed in: %+v", due)
	}
	ana.SignedIn = true
	due := dueHeld(held, []person{ana, ben}, now)
	if len(due) != 1 || len(due[ana]) != 1 || due[ana][0].Name != "Acme.Notes" {
		t.Errorf("due as ana signs in: %+v, want her notes alone, the editor having just been tried", due)
	}
	if due := dueHeld(held, []person{ana, ben}, now.Add(heldAgain)); len(due[ana]) != 2 {
		t.Errorf("one that failed is not tried again after %s: %+v", heldAgain, due)
	}
}

// What is held outlives the agent, and is gone once dropped.
func TestWhatIsHeldIsKept(t *testing.T) {
	t.Cleanup(func() { heldUpdates = kept{} })
	heldUpdates = kept{}
	holdUpdate(heldUpdate{SID: "S-1", Who: "ana", Name: "Acme.Notes", Target: "2.5"})
	file := t.TempDir() + "/agent.json.held"
	heldUpdates.write(file)
	heldUpdates = kept{}
	heldUpdates.read(file, heldFor)
	if h := heldNow()[heldKey("S-1", "Acme.Notes")]; h.Target != "2.5" || h.Who != "ana" {
		t.Fatalf("what was held came back as %+v", heldNow())
	}
	heldUpdates.drop(heldKey("S-1", "Acme.Notes"))
	heldUpdates.write(file)
	heldUpdates = kept{}
	if n := heldUpdates.read(file, heldFor); n != 0 {
		t.Errorf("%d dropped updates came back from the file", n)
	}
}

// Which programs are ordinary ones is read from winget's own account of
// each, as winget 1.30.319 printed it on a Windows 11 machine.
func TestPackagedApplicationsAreToldFromOrdinaryPrograms(t *testing.T) {
	raw, err := os.ReadFile("testdata/winget-list-details-1.30.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := wingetOrdinary(string(raw))
	if len(got) != 1 || !got["Microsoft.OneDrive"] {
		t.Errorf("the ordinary programs were read as %v, want Microsoft.OneDrive alone", got)
	}
	// One that is there both ways is not taken for an ordinary one.
	both := "Acme [Acme.App]\nLocal Identifier: ARP\\User\\X64\\Acme\n(2/2) Acme [Acme.App]\nLocal Identifier: MSIX\\Acme_1.0_x64__abc\n"
	if got := wingetOrdinary(both); len(got) != 0 {
		t.Errorf("a program that is also a packaged application was read as an ordinary one: %v", got)
	}
	if got := wingetOrdinary("An unexpected error occurred\n"); len(got) != 0 {
		t.Errorf("an error was read as programs: %v", got)
	}
}

// What was read as somebody is kept, and comes back as it was put.
func TestWhatWasReadAsSomebodyIsKept(t *testing.T) {
	t.Cleanup(func() { peopleRead = kept{} })
	peopleRead = kept{}
	keepPerson("S-1-5-21-1-1001", personRead{Name: `ACME-PC\ana`, Updates: []Update{{Provider: "winget-user", Name: "Acme.Editor", Current: "1.0", Target: "1.2"}}})
	file := t.TempDir() + "/agent.json.people"
	peopleRead.write(file)
	peopleRead = kept{}
	if n := peopleRead.read(file, peopleKept); n != 1 {
		t.Fatalf("%d people were read back from the file, want 1", n)
	}
	known := peopleKnown()
	p, ok := known["S-1-5-21-1-1001"]
	if !ok || p.Name != `ACME-PC\ana` || len(p.Updates) != 1 || p.Updates[0].Name != "Acme.Editor" {
		t.Fatalf("what was kept came back as %+v", known)
	}
}
