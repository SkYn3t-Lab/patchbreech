// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// What somebody guessing would try first counts for nothing in a new
// password: the account's name and address, the program's name, and the words
// the organization listed, in any case. A long password may hold them.
func TestCommonWordsCountForNothingInAPassword(t *testing.T) {
	s := newSite(t)
	s.set("password_words", "Rocketworks  acme,acme")
	if got := s.p.Settings.PasswordWords; got != "rocketworks, acme" {
		t.Errorf("the words are kept as %q", got)
	}
	add := func(name, password string) error {
		return s.p.AddAccount(builtIn, name, "viewer", password, name+"@springfield.example.org")
	}
	for _, easy := range []string{"patchbreech2026", "Patchbreech-Patchbreech", "RocketWorks-2026", "acmeacmeacmeacme", "lee.marvin-2026!", "marvinmarvin1234", "springfield-1234", "short"} {
		if err := add("lee.marvin", easy); err == nil || !strings.Contains(err.Error(), "12 characters") {
			t.Errorf("%q is taken: %v", easy, err)
		}
	}
	if err := add("lee.marvin", "marvin sings in the rain at rocketworks"); err != nil {
		t.Errorf("a long password with a name in it: %v", err)
	}
	// Changing one goes by the same rule, from the person's own page too.
	ann := s.account("ann", "viewer")
	if code, page := ann.post("/account", url.Values{"current": {"ann-password-12345"}, "password": {"patchbreech-acme-1"}}); code != http.StatusBadRequest || !strings.Contains(page, "easy to guess") {
		t.Errorf("an easy one on the account page: %d", code)
	}
	if err := s.p.ChangeAccount(builtIn, "ann", "password", "rocketworks-2026"); err == nil {
		t.Error("an administrator sets an easy one")
	}
	for _, wrong := range []string{"ab", strings.Repeat("x", 41)} {
		if _, err := checkPasswordWords(wrong); err == nil {
			t.Errorf("%q is taken as a word", wrong)
		}
	}
}

// A password is kept as its hash and fits that hash alone, and nothing fits
// an account that has none.
func TestAPasswordFitsItsOwnHashAlone(t *testing.T) {
	const password = "a password of some length"
	var made Account
	if err := made.setPassword(password, nil); err != nil {
		t.Fatal(err)
	}
	if len(made.Hash) != 64 || len(made.Salt) != 32 || made.Rounds != passwordRounds {
		t.Errorf("kept as a hash of %d, a salt of %d, %d rounds", len(made.Hash), len(made.Salt), made.Rounds)
	}
	if !made.matches(password) || made.matches(password+"x") || made.matches("") {
		t.Errorf("its own: %v, another: %v, none: %v", made.matches(password), made.matches(password+"x"), made.matches(""))
	}
	for _, a := range []Account{{}, {Salt: "00", Rounds: 1}, {Hash: "00", Rounds: 1}, {Salt: made.Salt, Rounds: made.Rounds}} {
		for _, typed := range []string{"", "x", password} {
			if a.matches(typed) {
				t.Errorf("%q fits an account with the salt %q and the hash %q", typed, a.Salt, a.Hash)
			}
		}
	}
}
