// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

func TestAPortalThatTakesNoPasswords(t *testing.T) {
	s, f := setUpSSO(t)
	p := s.p
	if err := p.AddAccount(builtIn, "kim", "admin", "a-long-enough-password", ""); err != nil {
		t.Fatal(err)
	}
	off := map[string]string{"password_sign_in": passwordsOff}

	// Nobody who did not come through a provider turns it on: the token, an
	// API key or a setup document (no provider), a made-up provider name,
	// and an administrator who is not connected.
	for _, c := range []struct{ who, through string }{{builtIn, ""}, {"kim", ""}, {"kim", "Nobody"}, {"kim", "Acme"}} {
		bad, err := p.changeSettings(c.who, c.through, off)
		if err != nil || bad["password_sign_in"] == "" || p.noPasswords() {
			t.Fatalf("%q through %q turned passwords off: %v %v", c.who, c.through, bad, err)
		}
	}
	p.mu.Lock()
	name := p.Providers[0].Name
	p.accounts["kim"].SSO = []SSOLink{{Provider: p.Providers[0].ID, Issuer: f.issuer, Subject: f.subject}}
	p.mu.Unlock()
	p.mu.Lock()
	later := time.Now().Add(time.Hour)
	p.sessions["password"] = &session{User: "kim", Expires: later}
	p.sessions["provider"] = &session{User: "kim", Through: name, Expires: later}
	p.sessions["token"] = &session{Expires: later}
	p.done()
	if bad, err := p.changeSettings("kim", name, off); err != nil || len(bad) > 0 || !p.noPasswords() {
		t.Fatalf("an administrator signed in through %s could not turn passwords off: %v %v", name, bad, err)
	}
	p.mu.Lock()
	_, password := p.sessions["password"]
	_, provider := p.sessions["provider"]
	_, token := p.sessions["token"]
	p.done()
	if password || !provider || !token {
		t.Errorf("sessions left: password %t, provider %t, token %t; want false, true, true", password, provider, token)
	}

	if p.checkPassword("kim", "a-long-enough-password") {
		t.Error("a password is still good")
	}
	if err := p.AddAccount("kim", "alex", "viewer", "a-long-enough-password", ""); err == nil {
		t.Error("an account was made by hand")
	}
	if err := p.ChangeAccount("kim", "kim", "password", "another-long-password"); err == nil {
		t.Error("a password was set")
	}
	if _, err := p.StartSecondFactor("kim"); err == nil {
		t.Error("a second factor was started")
	}
	if err := p.DisconnectSSO("kim", p.Providers[0].ID); err != errOnlyWayIn {
		t.Errorf("the only way in was disconnected: %v", err)
	}
	if err := p.DeleteProvider("kim", p.Providers[0].ID); err == nil {
		t.Error("the only administrator's provider was removed")
	}
	v := p.Providers[0]
	v.Off = true
	if err := p.SaveProvider("kim", v, false); err == nil {
		t.Error("the only administrator's provider was turned off")
	}

	b := newCaller(t)
	for _, who := range []string{"kim", "nobody"} {
		status, body, _ := sendForm(t, b, s.srv.URL+"/login", url.Values{"name": {who}, "token": {"a-long-enough-password"}})
		if status != 401 || !strings.Contains(body, "takes no passwords") {
			t.Errorf("a password sign-in of %s: %d", who, status)
		}
	}
	if _, body, _ := b.get(s.srv.URL + "/login"); strings.Contains(body, `type="password"`) || !strings.Contains(body, "Sign in with "+name) {
		t.Error("the sign-in page still asks for a password, or offers no provider")
	}
	p.mu.Lock()
	tokenText := "the-administrator-token"
	p.Admin = hostos.HashOf(tokenText)
	p.done()
	if status, _, next := sendForm(t, b, s.srv.URL+"/login", url.Values{"with": {"token"}, "token": {tokenText}}); status != 303 || next != "/" {
		t.Errorf("the administrator token: %d %s", status, next)
	}

	// The token takes the way back.
	if bad, err := p.ChangeSettings(builtIn, map[string]string{"password_sign_in": ""}); err != nil || len(bad) > 0 || p.noPasswords() {
		t.Fatalf("passwords could not be allowed again: %v %v", bad, err)
	}
}

// Where there is no password to ask for again, a sign-in through a
// provider that is a short while old stands for it, and nothing else does.
func TestWithoutPasswordsARecentProviderSignInIsAskedFor(t *testing.T) {
	s, _ := setUpSSO(t)
	p := s.p
	p.mu.Lock()
	p.Settings.PasswordSignIn = passwordsOff
	now := time.Now()
	for id, one := range map[string]*session{
		"fresh":    {User: "kim", Through: "Acme", Opened: now},
		"old":      {User: "kim", Through: "Acme", Opened: now.Add(-freshSignIn - time.Second)},
		"password": {User: "kim", Opened: now},
		"another":  {User: "lee", Through: "Acme", Opened: now},
	} {
		one.Expires = now.Add(time.Hour)
		p.sessions[hostos.HashOf(id)] = one
	}
	p.done()
	for id, good := range map[string]bool{"fresh": true, "old": false, "password": false, "another": false, "none": false} {
		r := httptest.NewRequest("POST", "/account/sessions", nil)
		r.AddCookie(p.cookie("pb_session", id, 60, true))
		if err := p.passwordAgain(r, "kim", ""); (err == nil) != good {
			t.Errorf("a %s sign-in: %v", id, err)
		}
	}
}
