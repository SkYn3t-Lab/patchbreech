// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/url"
	"strings"
	"testing"
)

func TestSigningOutAtTheProvider(t *testing.T) {
	s, f := setUpSSO(t)
	p := s.p
	base := s.srv.URL
	if err := p.AddAccount(builtIn, "kim", "viewer", "a-long-enough-password", ""); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.accounts["kim"].SSO = []SSOLink{{Provider: "acme", Issuer: f.issuer, Subject: f.subject}}
	p.mu.Unlock()

	// signInAndOut signs in through the provider and out again, and returns
	// where the portal sends the browser then.
	signInAndOut := func() string {
		b := newCaller(t)
		_, _, to := b.get(base + "/login/sso/acme")
		if status, body, _, _ := throughProvider(t, b, to, f); status != 200 {
			t.Fatalf("signing in: %d %s", status, body)
		}
		csrf := ""
		p.mu.Lock()
		for _, one := range p.sessions {
			csrf = one.CSRF
		}
		p.mu.Unlock()
		_, _, next := sendForm(t, b, base+"/logout", url.Values{"csrf": {csrf}})
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(p.sessions) != 0 || len(p.hints) != 0 {
			t.Fatalf("after signing out there are %d sessions and %d tokens kept", len(p.sessions), len(p.hints))
		}
		return next
	}

	// A provider that does not ask for it is not told.
	if next := signInAndOut(); next != "/login" {
		t.Fatalf("signing out without it: %s", next)
	}
	v, _ := p.provider("acme")
	v.SignOut = true
	if err := p.SaveProvider(builtIn, v, false); err != nil {
		t.Fatal(err)
	}
	next := signInAndOut()
	at, err := url.Parse(next)
	if err != nil || !strings.HasPrefix(next, f.issuer+"/logout?") {
		t.Fatalf("signing out goes to %s", next)
	}
	q := at.Query()
	if q.Get("keep") != "1" || q.Get("client_id") != f.client || q.Get("post_logout_redirect_uri") != base+"/login" || strings.Count(q.Get("id_token_hint"), ".") != 2 {
		t.Errorf("the provider is asked with %v", q)
	}
}
