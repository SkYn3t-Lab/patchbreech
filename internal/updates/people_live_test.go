// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build windows

package updates

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What is installed for one person, on a real Windows machine, by the
// system account. It installs real updates, so it runs only when told
// which: PATCHBREECH_TEST_WINGET_USER is their identifiers with commas
// between, or "list" to install nothing. Build it with "go test -c" for
// Windows and start it there as the system account.
func TestLiveUpdatesInstalledForOnePerson(t *testing.T) {
	ask := os.Getenv("PATCHBREECH_TEST_WINGET_USER")
	if ask == "" {
		t.Skip("PATCHBREECH_TEST_WINGET_USER is not set")
	}
	if !RunsAsSystem() {
		t.Fatal("this test has to run as the system account")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	p := WingetPeopleProvider{}
	p.proxy = os.Getenv("PATCHBREECH_TEST_PROXY")
	if !p.Present(ctx) {
		t.Fatal("the kind is not present for the system account")
	}
	people, err := Everybody()
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range people {
		out, err := AsPerson{Who: who}.Run(ctx, System32("whoami.exe"), "/groups", "/fo", "csv", "/nh")
		if err != nil {
			t.Errorf("nothing runs as %s: %v", who.Name, err)
			continue
		}
		if !strings.Contains(out, "S-1-16-8192") {
			t.Errorf("what runs as %s is not at the level of ordinary programs", who.Name)
		}
		t.Logf("person: signed in %v", who.SignedIn)
	}
	list := func() map[string]model.Update {
		start := time.Now()
		found, err := p.Scan(ctx)
		if err != nil {
			t.Fatal(err)
		}
		by := map[string]model.Update{}
		for _, u := range found {
			by[u.Name] = u
			t.Logf("pending: %s %s -> %s %s", u.Name, u.Current, u.Target, u.Blocked)
		}
		t.Logf("%d pending, read in %.1f s", len(found), time.Since(start).Seconds())
		return by
	}
	before := list()
	for _, one := range PeoplePrograms() {
		t.Logf("program: %s %s, known to no source: %v", one.Name, one.Version, one.NoSource)
	}
	if ask == "list" {
		return
	}
	for _, id := range strings.Split(ask, ",") {
		u, ok := before[id]
		if !ok {
			t.Errorf("%s is not pending", id)
			continue
		}
		start := time.Now()
		if err := p.Apply(ctx, []model.Update{u}); err != nil {
			var ran *hostos.RanError
			errors.As(err, &ran)
			if ran == nil {
				ran = &hostos.RanError{}
			}
			t.Errorf("%s was not installed: %v\n%s", id, err, cleanPrinted(wingetPeopleKind, ran.Printed))
		}
		t.Logf("%s: the install took %.0f s", id, time.Since(start).Seconds())
	}
	after := list()
	for _, h := range heldNow() {
		t.Logf("left for the sign-in: %s of the family %q", h.Name, h.Family)
	}
	for _, id := range strings.Split(ask, ",") {
		if u, still := after[id]; still && u.Restart == signInPending {
			t.Logf("%s is held until its person signs in", id)
		} else if still {
			t.Errorf("%s is still pending: %s -> %s", id, u.Current, u.Target)
		}
	}
}
