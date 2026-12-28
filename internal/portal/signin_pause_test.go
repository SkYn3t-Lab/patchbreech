// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// signInFrom tries a name and a password as a browser at an address would,
// behind the proxy the site is told it has, and gives the status: 303 for
// signed in, 401 for refused.
func (s *site) signInFrom(address, name, password string) int {
	s.t.Helper()
	req, _ := http.NewRequest("POST", s.srv.URL+"/login", strings.NewReader(url.Values{"name": {name}, "token": {password}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-For", address)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// pausing is a site behind a proxy with two accounts, and the password of
// each.
func pausing(t *testing.T) (s *site, right func(name string) string) {
	s = newSite(t)
	s.p.proxied = true
	for _, name := range []string{"ann", "bob"} {
		if err := s.p.AddAccount(builtIn, name, "operator", name+"-password-12345", ""); err != nil {
			t.Fatal(err)
		}
	}
	return s, func(name string) string { return name + "-password-12345" }
}

// Whoever fails ten times pauses the address they fail from, for sign-in
// and for keys, and nobody at another address.
func TestOneAddressPausesItselfAlone(t *testing.T) {
	s, right := pausing(t)
	const guesser, other = "203.0.113.9", "198.51.100.7"
	most := s.p.Cfg().SignInFailures
	for i := 0; i < most; i++ {
		// A name no account has, so that no account is what gets paused.
		if code := s.signInFrom(guesser, fmt.Sprintf("nobody-%d", i), "a-wrong-password-1"); code != http.StatusUnauthorized {
			t.Fatalf("a wrong sign-in: %d", code)
		}
	}
	if code := s.signInFrom(guesser, "bob", right("bob")); code != http.StatusUnauthorized {
		t.Errorf("the address that failed %d times signs in with a right password: %d", most, code)
	}
	if code := s.signInFrom(other, "bob", right("bob")); code != http.StatusSeeOther {
		t.Errorf("somebody at another address is kept out by it: %d", code)
	}
	key := s.key("bob", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll})
	ask := func(address string) int {
		req, _ := http.NewRequest("GET", s.srv.URL+"/api/v2/devices", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("X-Forwarded-For", address)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := ask(guesser); code != http.StatusTooManyRequests {
		t.Errorf("a key from the address that failed: %d", code)
	}
	if code := ask(other); code != http.StatusOK {
		t.Errorf("a key from another address is kept out by it: %d", code)
	}
	// A device that joins from another address is not kept out either.
	token, _ := s.p.NewEnrollToken()
	if _, _, err := s.p.EnrollFrom(guesser, token, "late-01"); err == nil {
		t.Error("a machine joins from the address that failed")
	}
	if _, _, err := s.p.EnrollFrom(other, token, "late-01"); err != nil {
		t.Errorf("a machine at another address is kept out by it: %v", err)
	}
}

// An account that is guessed at from many addresses is paused, from
// wherever, and no other account is.
func TestAnAccountGuessedAtIsPausedAlone(t *testing.T) {
	s, right := pausing(t)
	most := s.p.Cfg().SignInFailures
	for i := 0; i < most; i++ {
		if code := s.signInFrom(fmt.Sprintf("203.0.113.%d", i+1), "ann", "a-wrong-password-1"); code != http.StatusUnauthorized {
			t.Fatalf("a wrong sign-in: %d", code)
		}
	}
	if code := s.signInFrom("198.51.100.7", "ann", right("ann")); code != http.StatusUnauthorized {
		t.Errorf("an account guessed at %d times is signed in to within the minute: %d", most, code)
	}
	if code := s.signInFrom("198.51.100.7", "bob", right("bob")); code != http.StatusSeeOther {
		t.Errorf("another account is kept out by it: %d", code)
	}
	// One of the addresses that guessed failed once, which pauses nobody.
	if code := s.signInFrom("203.0.113.1", "bob", right("bob")); code != http.StatusSeeOther {
		t.Errorf("an address that failed once is kept out: %d", code)
	}
}

// Guessing from many addresses at many names pauses everybody only at ten
// times what pauses one address.
func TestEverybodyTogetherPausesAll(t *testing.T) {
	s, right := pausing(t)
	if _, err := s.p.ChangeSettings(builtIn, map[string]string{"sign_in_failures": "3"}); err != nil {
		t.Fatal(err)
	}
	wide := 3 * failuresWide
	for i := 0; i < wide-1; i++ {
		if code := s.signInFrom(fmt.Sprintf("203.0.113.%d", i+1), fmt.Sprintf("nobody-%d", i), "a-wrong-password-1"); code != http.StatusUnauthorized {
			t.Fatalf("a wrong sign-in: %d", code)
		}
	}
	if code := s.signInFrom("198.51.100.7", "bob", right("bob")); code != http.StatusSeeOther {
		t.Errorf("%d failures from everywhere pause everybody: %d", wide-1, code)
	}
	if code := s.signInFrom("203.0.113.200", "nobody", "a-wrong-password-1"); code != http.StatusUnauthorized {
		t.Fatalf("a wrong sign-in: %d", code)
	}
	if code := s.signInFrom("198.51.100.7", "ann", right("ann")); code != http.StatusUnauthorized {
		t.Errorf("%d failures from everywhere pause nobody: %d", wide, code)
	}
	s.p.mu.Lock()
	kept := len(s.p.failures)
	s.p.done()
	if kept != wide {
		t.Errorf("%d failures are kept, and a paused attempt is not counted: %d", wide, kept)
	}
}
