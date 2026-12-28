// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A one-time code signs in once: the code that was taken, and every code
// before it, is refused from then on.
func TestAOneTimeCodeWorksOnce(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	secret, err := s.p.StartSecondFactor("alex")
	if err != nil {
		t.Fatal(err)
	}
	key, err := keyText.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	step := uint64(time.Now().Unix() / 30)
	first, next := codeAt(key, step), codeAt(key, step+1)
	if err := s.p.ConfirmSecondFactor("alex", first); err != nil {
		t.Fatalf("the code that turns the second factor on: %v", err)
	}
	if s.p.checkCode("alex", first) {
		t.Error("the code that turned the second factor on signed in afterward")
	}
	if !s.p.checkCode("alex", next) {
		t.Fatal("a code nobody had used was refused")
	}
	if s.p.checkCode("alex", next) {
		t.Error("a code was taken twice")
	}
	if s.p.checkCode("alex", first) {
		t.Error("an earlier code was taken after a later one")
	}
	if s.p.checkCode("alex", "") {
		t.Error("no code at all was taken")
	}
}

// An account that is turned off, or deleted, is signed out everywhere at
// once, and so is one whose password an administrator sets.
func TestAnAccountTurnedOffIsSignedOut(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for name, change := range map[string][2]string{
		"vera": {"disable", ""},
		"omar": {"delete", ""},
		"nina": {"password", "another-password-12345"},
	} {
		v := s.account(name, "viewer")
		if status, _ := v.get("/account"); status != http.StatusOK {
			t.Fatalf("%s is not signed in to begin with: %d", name, status)
		}
		if err := s.p.ChangeAccount(builtIn, name, change[0], change[1]); err != nil {
			t.Fatalf("%s, %s: %v", name, change[0], err)
		}
		if status, _ := v.get("/account"); status == http.StatusOK {
			t.Errorf("%s is still signed in after %s", name, change[0])
		}
		if n := s.p.sessionsOf(name); n != 0 {
			t.Errorf("%s has %d sessions after %s", name, n, change[0])
		}
	}
}
