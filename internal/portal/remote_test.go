// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Behind a proxy the address a request came from is the one the proxy wrote,
// the last of X-Forwarded-For. An address the client put in front of it is
// not believed, or a refused sign-in could be logged as coming from anywhere.
func TestTheAddressARequestCameFrom(t *testing.T) {
	ask := func(said ...string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "198.51.100.7:40000"
		for _, s := range said {
			r.Header.Add("X-Forwarded-For", s)
		}
		return r
	}
	direct, proxied := &Portal{}, &Portal{proxied: true}
	for _, c := range []struct {
		name string
		p    *Portal
		r    *http.Request
		want string
	}{
		{"no proxy, no header", direct, ask(), "198.51.100.7"},
		{"no proxy, a header the client sent", direct, ask("203.0.113.9"), "198.51.100.7"},
		{"a proxy that wrote one address", proxied, ask("203.0.113.9"), "203.0.113.9"},
		{"a proxy that added to what the client sent", proxied, ask("192.0.2.66, 203.0.113.9"), "203.0.113.9"},
		{"the same as two header lines", proxied, ask("192.0.2.66", "203.0.113.9"), "203.0.113.9"},
		{"a proxy that wrote nothing", proxied, ask(), "198.51.100.7"},
		{"an empty last value", proxied, ask("192.0.2.66, "), "198.51.100.7"},
	} {
		if got := c.p.remote(c.r); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
