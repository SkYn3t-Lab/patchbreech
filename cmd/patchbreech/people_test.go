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
// offered when somebody who has it is signed in, and says whom it waits
// for when nobody is.
func TestWhatIsPendingForPeopleWaitsForThoseWhoAreAway(t *testing.T) {
	day := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	known := map[string]personAt{
		"S-1-5-21-1-1001": {personRead{Name: `ACME-PC\ana`, Updates: []Update{
			{Provider: "winget-user", Name: "Acme.Editor", Current: "1.0", Target: "1.2"},
			{Provider: "winget-user", Name: "Acme.Player", Current: "3.0", Target: "3.1"},
		}}, time.Now()},
		"S-1-5-21-1-1002": {personRead{Name: `ACME-PC\ben`, Updates: []Update{
			{Provider: "winget-user", Name: "Acme.Editor", Current: "0.9", Target: "1.2"},
			{Provider: "winget-user", Name: "Acme.Notes", Current: "2.0", Target: "2.5"},
		}}, day},
		"S-1-5-21-1-1003": {personRead{Name: `ACME-PC\cho`, Updates: []Update{
			{Provider: "winget-user", Name: "Acme.Notes", Current: "2.1", Target: "2.5"},
		}}, day.Add(-48 * time.Hour)},
	}
	ana := map[string]person{"S-1-5-21-1-1001": {SignedIn: true}}
	got := peopleUpdates(ana, known)
	if len(got) != 3 {
		t.Fatalf("got %d updates, want 3, one for each program: %+v", len(got), got)
	}
	by := map[string]Update{}
	for _, u := range got {
		by[u.Name] = u
	}
	// Ana is signed in and has both of hers.
	for _, name := range []string{"Acme.Editor", "Acme.Player"} {
		if by[name].Blocked != "" {
			t.Errorf("%s is installed for somebody who is signed in, and is held back: %q", name, by[name].Blocked)
		}
	}
	if by["Acme.Editor"].Current != "1.0" {
		t.Errorf("Acme.Editor is at %q, want the version of the person who is signed in, 1.0", by["Acme.Editor"].Current)
	}
	// Notes is Ben's and Cho's, and neither is here.
	why := by["Acme.Notes"].Blocked
	for _, want := range []string{`ACME-PC\ben`, `ACME-PC\cho`, "2026-12-20", "signed in"} {
		if !strings.Contains(why, want) {
			t.Errorf("why Acme.Notes waits does not say %q: %q", want, why)
		}
	}
	if len(why) > 255 {
		t.Errorf("why an update waits is %d characters, and a portal keeps 255", len(why))
	}

	// With nobody signed in, everything waits.
	for _, u := range peopleUpdates(nil, known) {
		if u.Blocked == "" {
			t.Errorf("%s is offered with nobody signed in", u.Name)
		}
	}
	// The same list in the same order every time.
	again := peopleUpdates(ana, known)
	for i := range got {
		if got[i].Name != again[i].Name || got[i].Blocked != again[i].Blocked {
			t.Fatalf("the list changed between two readings: %+v, then %+v", got[i], again[i])
		}
	}

	// Ben has an account of the machine itself, and so can be acted as
	// while he is away: his ordinary program is offered then, and his
	// packaged application waits for him.
	ben := known["S-1-5-21-1-1002"]
	ben.Ordinary = map[string]bool{"Acme.Editor": true}
	by = map[string]Update{}
	for _, u := range peopleUpdates(map[string]person{"S-1-5-21-1-1002": {}}, map[string]personAt{"S-1-5-21-1-1002": ben}) {
		by[u.Name] = u
	}
	if by["Acme.Editor"].Blocked != "" || by["Acme.Editor"].Current != "0.9" {
		t.Errorf("an ordinary program of somebody who is away is not offered: %+v", by["Acme.Editor"])
	}
	if !strings.Contains(by["Acme.Notes"].Blocked, `ACME-PC\ben`) {
		t.Errorf("a packaged application of somebody who is away is offered: %+v", by["Acme.Notes"])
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
