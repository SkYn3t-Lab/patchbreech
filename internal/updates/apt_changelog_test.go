// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestTheAddressAptNamesForAChangelog(t *testing.T) {
	for out, want := range map[string]string{
		"'https://changelogs.ubuntu.com/changelogs/pool/main/k/krb5/krb5_1.20.1-6ubuntu2.13/changelog' krb5.changelog\n":                               "https://changelogs.ubuntu.com/changelogs/pool/main/k/krb5/krb5_1.20.1-6ubuntu2.13/changelog",
		"Reading package lists...\n'https://metadata.ftp-master.debian.org/changelogs/main/k/krb5/krb5_1.21.3-5%2bdeb13u2_changelog' krb5.changelog\n": "https://metadata.ftp-master.debian.org/changelogs/main/k/krb5/krb5_1.21.3-5%2bdeb13u2_changelog",
		"E: Changelog unavailable for krb5=1.21.3-5+deb13u1\n":                                                                                         "",
	} {
		got := ""
		if m := aptAddress.FindStringSubmatch(out); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q gives %q, want %q", out, got, want)
		}
	}
}

// TestAPackageOfAnotherRepositoryHasNoChangelogToAskFor: that is an answer to
// keep, not a failure to come back to.
func TestAPackageOfAnotherRepositoryHasNoChangelogToAskFor(t *testing.T) {
	if _, err := changelogAt("'https://apt.postgresql.org/pub/repos/apt/pool/main/p/postgresql-common/postgresql-common_297.changelog' postgresql-common.changelog\n", "postgresql-common"); !errors.Is(err, errNoChangelog) {
		t.Error(err)
	}
	at, err := changelogAt("'http://changelogs.ubuntu.com/changelogs/pool/main/k/krb5/changelog' krb5.changelog\n", "krb5")
	if err != nil || at.String() != "https://changelogs.ubuntu.com/changelogs/pool/main/k/krb5/changelog" {
		t.Error(at, err)
	}
	if _, err := changelogAt("E: Changelog unavailable\n", "krb5"); err == nil || errors.Is(err, errNoChangelog) {
		t.Error(err)
	}
}

// TestAContainerCannotSendTheAgentAnywhere: the address comes out of the
// container, so only the two places that publish changelogs are opened, and
// a redirect to another is not followed.
func TestAContainerCannotSendTheAgentAnywhere(t *testing.T) {
	asked := 0
	inner := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++ }))
	defer inner.Close()
	for _, address := range []string{
		inner.URL + "/changelog",
		"http://changelogs.ubuntu.com/x",
		"https://changelogs.ubuntu.com:8443/x",
		"https://changelogs.ubuntu.com.example.com/x",
		"https://someone@changelogs.ubuntu.com/x",
		"file:///etc/shadow",
	} {
		at, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fetchChangelog(context.Background(), inner.Client(), at); err == nil || !strings.Contains(err.Error(), "is not where") {
			t.Errorf("%s: %v", address, err)
		}
	}

	sends := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, inner.URL+"/changelog", http.StatusFound)
			return
		}
		w.Write([]byte("krb5 (1.0-2) stable; urgency=high\n"))
	}))
	defer sends.Close()
	host := strings.TrimPrefix(sends.URL, "https://")
	before := changelogHosts
	changelogHosts = []string{host}
	defer func() { changelogHosts = before }()
	if _, err := fetchChangelog(context.Background(), sends.Client(), &url.URL{Scheme: "https", Host: host, Path: "/away"}); err == nil {
		t.Error("a redirect to another place was followed")
	}
	if asked != 0 {
		t.Errorf("another place was asked %d times", asked)
	}
	text, err := fetchChangelog(context.Background(), sends.Client(), &url.URL{Scheme: "https", Host: host, Path: "/krb5"})
	if err != nil || !strings.HasPrefix(text, "krb5 (1.0-2)") {
		t.Errorf("the changelog itself: %q, %v", text, err)
	}
}
