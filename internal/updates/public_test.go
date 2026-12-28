// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestWhichAddressesArePublic(t *testing.T) {
	for address, want := range map[string]bool{
		"1.1.1.1":              true,
		"2606:4700:4700::1111": true,
		"127.0.0.1":            false,
		"127.8.8.8":            false,
		"::1":                  false,
		"10.1.2.3":             false,
		"172.16.0.1":           false,
		"192.168.0.1":          false,
		"169.254.169.254":      false, // where a cloud keeps a machine's own secrets
		"100.64.0.1":           false,
		"0.0.0.0":              false,
		"0.1.2.3":              false,
		"198.18.0.1":           false,
		"240.0.0.1":            false,
		"224.0.0.1":            false,
		"fe80::1":              false,
		"fc00::1":              false,
		"fd12:3456::1":         false,
		"ff02::1":              false,
		"::":                   false,
	} {
		if got := isPublic(netip.MustParseAddr(address)); got != want {
			t.Errorf("%s is public: %v, want %v", address, got, want)
		}
	}
	// An IPv4 address written as an IPv6 one is the IPv4 one.
	if err := publicOnly("tcp6", "[::ffff:127.0.0.1]:443", nil); err == nil {
		t.Error("127.0.0.1 written as an IPv6 address was let through")
	}
	if err := publicOnly("tcp4", "1.1.1.1:443", nil); err != nil {
		t.Errorf("a public address was refused: %v", err)
	}
	if err := publicOnly("tcp4", "somewhere", nil); err == nil {
		t.Error("what is no address was let through")
	}
}

// A page somebody gave is not fetched from this machine, by its address or
// by a name that leads to it; a definition that came with an agent's work
// still is. (A page elsewhere that sends the fetch on to this machine meets
// the same check, which every connection passes; no test has such a page.)
func TestAGivenPageIsFetchedFromPublicAddressesAlone(t *testing.T) {
	asked := 0
	here := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++ }))
	defer here.Close()
	port := here.URL[strings.LastIndex(here.URL, ":"):]
	for _, address := range []string{here.URL + "/", "https://localhost" + port + "/", "https://[::ffff:127.0.0.1]" + port + "/"} {
		_, err := releaseProvider{public: true}.get(context.Background(), address)
		if err == nil || !strings.Contains(err.Error(), "which is this computer or a private network") {
			t.Errorf("%s: %v", address, err)
		}
	}
	if asked != 0 {
		t.Errorf("the service on this machine was asked %d times", asked)
	}
	// Without the mark the connection is made: what fails then is that this
	// test's certificate is nobody's.
	_, err := releaseProvider{}.get(context.Background(), here.URL+"/")
	if err == nil || strings.Contains(err.Error(), "private network") || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a definition of an agent's work: %v", err)
	}

	if !(releaseProvider{}).of(VendorProgram{Public: true}).public || (releaseProvider{}).of(VendorProgram{}).public || !(releaseProvider{public: true}).of(VendorProgram{}).public {
		t.Error("a program's mark does not reach what fetches for it")
	}
}
