// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestScoopReadsWhatOnePersonHas(t *testing.T) {
	out := strings.Join([]string{
		"app\t7zip\t22.01\t23.01\t",
		"app\tgit\t2.40.0\t2.41.0\tHeld package",
		"app\tcurl\t8.0\t8.1\tGlobal install",
		"app\tsame\t1.0\t1.0\t",
		"app\tahead\t2.0\t1.0\t",
		"app\tnight\tnightly-20260101\tnightly\t",
		"app\tbare\t1.0\t\t",
		"app\t--all\t1\t2\t",
		"WARN something",
	}, "\r\n")
	r := parseScoop(`host1\person`, out)
	var got []string
	for _, u := range r.Updates {
		got = append(got, u.Name+" "+u.Target)
		if (u.Name == "7zip") != (u.Blocked == "") {
			t.Errorf("%s: blocked %q", u.Name, u.Blocked)
		}
	}
	if want := "7zip 23.01,git 2.41.0,curl (for everybody) 8.1"; strings.Join(got, ",") != want {
		t.Errorf("%q", got)
	}
	if len(r.Programs) != 7 {
		t.Errorf("%d apps", len(r.Programs))
	}
}

func TestScoopSaysWhyItFailed(t *testing.T) {
	ended := errors.New("exit status 1")
	if got := scoopFailed("Updating Scoop...\r\nScoop uses Git to update itself. Run 'scoop install git' and try again.\r\n", ended); got.Error() != "Scoop uses Git to update itself. Run 'scoop install git' and try again." {
		t.Errorf("%q", got)
	}
	if got := scoopFailed(" \r\n", ended); got != ended {
		t.Errorf("%q", got)
	}
}

// An app one person holds and another does not is offered.
func TestScoopHeldByOnePersonIsOfferedForAnother(t *testing.T) {
	known := map[string]personAt{
		"a": {parseScoop("a", "app\tgit\t1\t2\tHeld package"), time.Now()},
		"b": {parseScoop("b", "app\tgit\t1\t2\t"), time.Now()},
	}
	got := peopleUpdates(known, nil)
	if len(got) != 1 || got[0].Blocked != "" {
		t.Errorf("%+v", got)
	}
}

// What is kept of Scoop is not taken for what winget said of a person.
func TestScoopAndWingetKeepTheirOwn(t *testing.T) {
	PeopleRead.put(scoopRead+"S-1-5-21-1", `{"name":"p","updates":[{"name":"git"}]}`)
	defer PeopleRead.drop(scoopRead + "S-1-5-21-1")
	if len(peopleKnown()) != 0 || len(scoopKnown()["S-1-5-21-1"].Updates) != 1 {
		t.Errorf("winget %v, Scoop %v", peopleKnown(), scoopKnown())
	}
	scoopApp, wingetProgram := heldUpdate{SID: "s", Name: "git", Scoop: true}, heldUpdate{SID: "s", Name: "git"}
	if scoopApp.key() == wingetProgram.key() {
		t.Error("an app of Scoop and a program of winget are held under one key")
	}
}
