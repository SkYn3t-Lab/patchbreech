// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import "testing"

func TestCheckEmail(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "",
		"  ":                           "",
		"Alex@Example.com":             "alex@example.com",
		" sam.jones@mail.example.org ": "sam.jones@mail.example.org",
	} {
		if got, err := checkEmail(in); err != nil || got != want {
			t.Errorf("checkEmail(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"alex", "alex@", "@example.com", "alex@localhost", "Alex <alex@example.com>", "a b@example.com", "alex@example.com\nbcc: x@example.com"} {
		if got, err := checkEmail(in); err == nil {
			t.Errorf("checkEmail(%q) accepted it as %q", in, got)
		}
	}
}

func TestAccountEmail(t *testing.T) {
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AddAccount("administrator", "alex", "admin", "a-long-enough-password", "not an address"); err == nil {
		t.Error("an account was made with a bad address")
	}
	if err := p.AddAccount("administrator", "alex", "admin", "a-long-enough-password", "alex@example.com"); err != nil {
		t.Fatal(err)
	}
	// An account may change its own address, though not its own rights.
	if err := p.ChangeAccount("alex", "alex", "email", "alex@example.org"); err != nil {
		t.Errorf("changing one's own address: %v", err)
	}
	if err := p.ChangeAccount("alex", "alex", "role", "viewer"); err == nil {
		t.Error("an account changed its own role")
	}
	if err := p.ChangeAccount("alex", "alex", "email", "nope"); err == nil {
		t.Error("a bad address was accepted")
	}
	// An address belongs to one account, and finds it whatever its case.
	if err := p.AddAccount("administrator", "sam", "viewer", "a-long-enough-password", "ALEX@example.org"); err == nil {
		t.Error("two accounts were given the same address")
	}
	if err := p.AddAccount("administrator", "sam", "viewer", "a-long-enough-password", "sam@example.org"); err != nil {
		t.Fatal(err)
	}
	if err := p.ChangeAccount("administrator", "sam", "email", "alex@example.org"); err == nil {
		t.Error("an account was moved onto another's address")
	}
	if got := p.accountByEmail(" Alex@Example.org "); got != "alex" {
		t.Errorf("the address finds %q", got)
	}
	if got := p.accountByEmail("nobody@example.org"); got != "" {
		t.Errorf("an unknown address finds %q", got)
	}
	p.mu.Lock()
	got := p.accounts["alex"].Email
	p.mu.Unlock()
	if got != "alex@example.org" {
		t.Errorf("the address is %q", got)
	}
}
