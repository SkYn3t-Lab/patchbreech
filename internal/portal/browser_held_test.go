// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Every answer tells the browser what it may load and where the page may be
// shown, and a portal reached over TLS tells it to use TLS from then on.
func TestTheHeadersEveryAnswerCarries(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	plain := httptest.NewServer(secureHeaders(s.srv.Config.Handler))
	defer plain.Close()
	tls := httptest.NewServer(overTLS(secureHeaders(s.srv.Config.Handler)))
	defer tls.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, path := range []string{"/login", "/devices", "/api/v2/devices", "/no-such-page", "/static/"} {
		resp, err := client.Get(plain.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		policy := resp.Header.Get("Content-Security-Policy")
		for _, part := range []string{"default-src 'self'", "object-src 'none'", "base-uri 'none'", "frame-ancestors 'none'", "form-action 'self'"} {
			if !strings.Contains(policy, part) {
				t.Errorf("%s: the content policy %q lacks %s", path, policy, part)
			}
		}
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options is %q", path, got)
		}
		if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy is %q", path, got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("%s: another site is allowed to read the answer: %q", path, got)
		}
		// Without TLS the header would be ignored by a browser, and is not sent.
		if got := resp.Header.Get("Strict-Transport-Security"); got != "" {
			t.Errorf("%s: a portal without TLS says %q", path, got)
		}
		resp, err = client.Get(tls.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Strict-Transport-Security"); got != "max-age=31536000; includeSubDomains" {
			t.Errorf("%s: over TLS, Strict-Transport-Security is %q", path, got)
		}
	}
}

// Over TLS a cookie of the portal's is one a browser takes from this host
// alone (the __Host- prefix), and the portal reads it under that name and
// under no other. Without TLS a browser would refuse the prefix, so the
// plain name stays.
func TestCookiesAreThisHostsAlone(t *testing.T) {
	defer logs.Reset()
	// The second site counts itself as reached over TLS from before its
	// first page is asked for.
	without, over := newSite(t), newSite(t)
	over.p.secure = true
	for _, s := range []*site{without, over} {
		if err := s.p.AddAccount(builtIn, "alex", "admin", "alex-password-12345", ""); err != nil {
			t.Fatal(err)
		}
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	signIn := func(s *site) *http.Cookie {
		resp, err := client.PostForm(s.srv.URL+"/login", url.Values{"name": {"alex"}, "token": {"alex-password-12345"}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || len(resp.Cookies()) != 1 {
			t.Fatalf("signing in: %d with %d cookies", resp.StatusCode, len(resp.Cookies()))
		}
		return resp.Cookies()[0]
	}
	account := func(s *site, name, value string) int {
		req, _ := http.NewRequest("GET", s.srv.URL+"/account", nil)
		req.AddCookie(&http.Cookie{Name: name, Value: value})
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	c := signIn(without)
	if c.Name != "pb_session" || c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("the session cookie without TLS: %+v", c)
	}
	if status := account(without, "pb_session", c.Value); status != 200 {
		t.Errorf("signed in without TLS: %d", status)
	}

	c = signIn(over)
	if c.Name != "__Host-pb_session" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("the session cookie over TLS: %+v", c)
	}
	if status := account(over, "__Host-pb_session", c.Value); status != 200 {
		t.Errorf("signed in over TLS: %d", status)
	}
	// The same value under the plain name, which another host could have
	// planted, signs nobody in.
	if status := account(over, "pb_session", c.Value); status == 200 {
		t.Error("over TLS the session was taken from a cookie without the prefix")
	}
}
