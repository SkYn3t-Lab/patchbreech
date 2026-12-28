// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What is pending for the people of a machine is one list: an update is
// offered while somebody has it for whom it was not accepted, and one that
// is held for everybody who has it says whose sign-in it waits for.
func TestWhatIsPendingForPeopleIsOfferedUntilItIsAccepted(t *testing.T) {
	const ana, ben, cho = "S-1-5-21-1-1001", "S-1-5-21-1-1002", "S-1-5-21-1-1003"
	known := map[string]personAt{
		ana: {personRead{Name: `ACME-PC\ana`, Updates: []model.Update{
			{Provider: "winget-user", Name: "Acme.Editor", Current: "1.0", Target: "1.2"},
			{Provider: "winget-user", Name: "Acme.Player", Current: "3.0", Target: "3.1"},
		}}, time.Now()},
		ben: {personRead{Name: `ACME-PC\ben`, Updates: []model.Update{
			{Provider: "winget-user", Name: "Acme.Editor", Current: "0.9", Target: "1.2"},
			{Provider: "winget-user", Name: "Acme.Notes", Current: "2.0", Target: "2.5"},
		}}, time.Now()},
		cho: {personRead{Name: `ACME-PC\cho`, Updates: []model.Update{
			{Provider: "winget-user", Name: "Acme.Notes", Current: "2.1", Target: "2.5"},
		}}, time.Now()},
	}
	list := func(held ...string) map[string]model.Update {
		h := map[string]heldUpdate{}
		for _, key := range held {
			_, name, _ := strings.Cut(key, "\n")
			h[key] = heldUpdate{Name: name, Target: map[string]string{"Acme.Editor": "1.2", "Acme.Notes": "2.5"}[name], Ordinary: true}
		}
		by := map[string]model.Update{}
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
	if len(notes.Blocked) > BlockedMost {
		t.Errorf("why an update waits is %d characters, and a portal keeps %d", len(notes.Blocked), BlockedMost)
	}
	// A job that asked for it takes it as accepted, and does not fail.
	done, left := settledAfter([]model.Update{{Provider: "winget-user", Name: "Acme.Notes", Current: "2.0", Target: "2.5"}}, []model.Update{notes})
	if len(left) != 0 || len(done) != 1 || done[0].Detail != waitsForSignIn {
		t.Errorf("an update held for a sign-in ended a job as %+v, left %+v", done, left)
	}
}

// A packaged application whose files are installed is not listed, and a
// newer version of it is.
func TestAPackagedApplicationIsDoneOnceItsFilesAreInstalled(t *testing.T) {
	const ana = "S-1-5-21-1-1001"
	known := map[string]personAt{ana: {personRead{Name: `ACME-PC\ana`, Updates: []model.Update{{Provider: "winget-user", Name: "Acme.Chat", Current: "1.0", Target: "2.0"}}}, time.Now()}}
	held := map[string]heldUpdate{heldKey(ana, "Acme.Chat"): {SID: ana, Name: "Acme.Chat", Target: "2.0", Family: "Acme.Chat_8wekyb3d8bbwe"}}
	if got := peopleUpdates(known, held); len(got) != 0 {
		t.Errorf("it is still listed: %+v", got)
	}
	known[ana].Updates[0].Target = "2.1"
	if got := peopleUpdates(known, held); len(got) != 1 || got[0].Blocked != "" {
		t.Errorf("a newer version is not offered: %+v", got)
	}

	t.Cleanup(func() { HeldUpdates = kept{} })
	HeldUpdates = kept{}
	holdUpdate(held[heldKey(ana, "Acme.Chat")])
	done, left := settledAfter([]model.Update{{Provider: "winget-user", Name: "Acme.Chat", Current: "1.0", Target: "2.0"}}, nil)
	if len(left) != 0 || len(done) != 1 || done[0].Status != "installed" || done[0].Detail != movesAtSignIn {
		t.Errorf("the job says %+v, left %+v", done, left)
	}
}

// The newest version among what the scripts print is found by its numbers.
func TestTheNewestFilesOfAPackageAreFound(t *testing.T) {
	out := "files\tMicrosoft.WindowsTerminal_1.24.11321.0_x64__8wekyb3d8bbwe\r\nfiles\tMicrosoft.WindowsTerminal_1.25.3551.0_x64__8wekyb3d8bbwe\r\nfiles\tMicrosoft.WindowsTerminal_1.9.9999.0_x64__8wekyb3d8bbwe\r\n"
	if got := newestFiles(out); got != "1.25.3551.0" {
		t.Errorf("the newest was read as %q", got)
	}
	if got := newestFiles("none\r\n"); got != "" {
		t.Errorf("no files were read as %q", got)
	}
	for _, bad := range []string{"", "Acme", "Acme'; exit #_8wekyb3d8bbwe", "Acme.Chat_8wekyb3d8bbwe; x"} {
		if familyShape.MatchString(bad) {
			t.Errorf("%q passes for a family of packages", bad)
		}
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
	t.Cleanup(func() { HeldUpdates = kept{} })
	HeldUpdates = kept{}
	holdUpdate(heldUpdate{SID: "S-1", Who: "ana", Name: "Acme.Notes", Target: "2.5"})
	file := t.TempDir() + "/agent.json.held"
	HeldUpdates.Write(file)
	HeldUpdates = kept{}
	HeldUpdates.Read(file, HeldFor)
	if h := heldNow()[heldKey("S-1", "Acme.Notes")]; h.Target != "2.5" || h.Who != "ana" {
		t.Fatalf("what was held came back as %+v", heldNow())
	}
	HeldUpdates.drop(heldKey("S-1", "Acme.Notes"))
	HeldUpdates.Write(file)
	HeldUpdates = kept{}
	if n := HeldUpdates.Read(file, HeldFor); n != 0 {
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
	programs, got, family := wingetSorts(string(raw))
	want := []model.Package{{Kind: "windows", Name: "Photos", Version: "26.218.1108.0006", NoSource: true}, {Kind: "windows", Name: "Microsoft OneDrive", Version: "26.218.1108.0006", ID: "Microsoft.OneDrive"}}
	if !reflect.DeepEqual(programs, want) {
		t.Errorf("the person's programs were read as %+v, want %+v", programs, want)
	}
	if f := family["Microsoft.WindowsTerminal"]; f != "microsoft.windowsterminal_8wekyb3d8bbwe" || !familyShape.MatchString(f) || family["Microsoft.OneDrive"] != "" {
		t.Errorf("the families of packages were read as %v", family)
	}
	if len(got) != 1 || !got["Microsoft.OneDrive"] {
		t.Errorf("the ordinary programs were read as %v, want Microsoft.OneDrive alone", got)
	}
	// One that is there both ways is not taken for an ordinary one.
	both := "Acme [Acme.App]\nLocal Identifier: ARP\\User\\X64\\Acme\n(2/2) Acme [Acme.App]\nLocal Identifier: MSIX\\Acme_1.0_x64__abc\n"
	if _, got, _ := wingetSorts(both); len(got) != 0 {
		t.Errorf("a program that is also a packaged application was read as an ordinary one: %v", got)
	}
	if programs, got, _ := wingetSorts("An unexpected error occurred\n"); len(got) != 0 || len(programs) != 0 {
		t.Errorf("an error was read as programs: %v", got)
	}
}

// A program of one person is in the machine's list with whose it is, and
// its identifier and name are read whatever they hold.
func TestAPersonsProgramsAreListedWithWhoseTheyAre(t *testing.T) {
	t.Cleanup(func() { PeopleRead = kept{} })
	PeopleRead = kept{}
	programs, _, _ := wingetSorts("\r   - \r   \\ \r                    \r(1/2) Acme: The Tool (beta) [ARP\\User\\X64\\Acme Tool & More]\r\nVersion: Unknown\r\n(2/2) Acme Chat [MSIX\\Acme.Chat_1.0.0.0_x64__8wekyb3d8bbwe]\r\nVersion: 1.0.0.0\r\n")
	keepPerson("S-1-5-21-1-1001", personRead{Name: `ACME-PC\ana`, Programs: programs})
	got := PeoplePrograms()
	if len(got) != 1 || got[0].Name != `Acme: The Tool (beta) (installed for ACME-PC\ana)` || !got[0].NoSource || got[0].Version != "" {
		t.Errorf("the machine's list has %+v", got)
	}
}

// What winget calls a person's program outlives a restart, and the name in the
// machine's list is taken apart again.
func TestAPersonsProgramKeepsItsID(t *testing.T) {
	t.Cleanup(func() { PeopleRead = kept{} })
	PeopleRead = kept{}
	programs, _, _ := wingetSorts("(1/1) Acme Editor (User) [Acme.Editor]\r\nVersion: 1.2\r\nLocal Identifier: ARP\\User\\X64\\AcmeEditor\r\n")
	keepPerson("S-1-5-21-1-1001", personRead{Name: `ACME-PC\ana`, Programs: programs})
	file := t.TempDir() + "/people"
	PeopleRead.Write(file)
	PeopleRead = kept{}
	PeopleRead.Read(file, PeopleKept)
	got := PeoplePrograms()
	if len(got) != 1 || got[0].ID != "Acme.Editor" || got[0].Version != "1.2" {
		t.Fatalf("the machine's list has %+v", got)
	}
	if name, who := InstalledFor(got[0].Name); name != "Acme Editor (User)" || who != `ACME-PC\ana` {
		t.Errorf("it is taken apart as %q of %q", name, who)
	}
	if name, who := InstalledFor("Acme Tool (x64)"); name != "Acme Tool (x64)" || who != "" {
		t.Errorf("one that everybody has is taken apart as %q of %q", name, who)
	}
}

// What was read as somebody is kept, and comes back as it was put.
func TestWhatWasReadAsSomebodyIsKept(t *testing.T) {
	t.Cleanup(func() { PeopleRead = kept{} })
	PeopleRead = kept{}
	keepPerson("S-1-5-21-1-1001", personRead{Name: `ACME-PC\ana`, Updates: []model.Update{{Provider: "winget-user", Name: "Acme.Editor", Current: "1.0", Target: "1.2"}}})
	file := t.TempDir() + "/agent.json.people"
	PeopleRead.Write(file)
	PeopleRead = kept{}
	if n := PeopleRead.Read(file, PeopleKept); n != 1 {
		t.Fatalf("%d people were read back from the file, want 1", n)
	}
	known := peopleKnown()
	p, ok := known["S-1-5-21-1-1001"]
	if !ok || p.Name != `ACME-PC\ana` || len(p.Updates) != 1 || p.Updates[0].Name != "Acme.Editor" {
		t.Fatalf("what was kept came back as %+v", known)
	}
}

// Somebody Windows has set no winget up for keeps the updates found while
// they had one, and their programs are read from the registry instead.
func TestSomebodyWithoutWingetIsNotLost(t *testing.T) {
	who := person{Name: `WEB-01\ada`, SID: "S-1-5-21-1-2-3-1001"}
	before := personRead{Name: who.Name, Updates: []model.Update{{Name: "sharkdp.fd", Current: "10.1.0", Target: "10.4.2"}}, Ordinary: map[string]bool{"sharkdp.fd": true}}
	got := withoutWinget(who, before, "pkg\twindows\tfd\t10.1.0\r\npkg\twindows\tNotes of Ada\t\r\n")
	if len(got.Updates) != 1 || !got.Ordinary["sharkdp.fd"] {
		t.Errorf("what was pending is lost: %+v", got)
	}
	want := []model.Package{{Kind: "windows", Name: "Notes of Ada", NoSource: true}, {Kind: "windows", Name: "fd", Version: "10.1.0", NoSource: true}}
	if !slices.Equal(got.Programs, want) {
		t.Errorf("the programs are %+v", got.Programs)
	}
	if got := withoutWinget(who, personRead{}, ""); got.Name != who.Name || len(got.Programs) != 0 {
		t.Errorf("somebody with nothing is %+v", got)
	}
}
