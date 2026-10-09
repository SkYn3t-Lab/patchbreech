// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// An update is matched to the installed package it is for by that
// package's kind and name as the package database gives them, for each
// program that finds updates; and an update that is for no package is
// matched to none.
func TestAnUpdateIsMatchedToItsInstalledPackage(t *testing.T) {
	for _, c := range []struct {
		provider, name string
		kind, as       string
		ok             bool
	}{
		{"apt", "libssl3", "apt", "libssl3", true},
		{"apt", "libc6:i386", "apt", "libc6", true},
		{"dnf", "openssl-libs.x86_64", "rpm", "openssl-libs", true},
		{"dnf", "tzdata.noarch", "rpm", "tzdata", true},
		{"dnf", "python3.11.x86_64", "rpm", "python3.11", true},
		{"dnf", "python3.11", "rpm", "python3.11", true}, // no architecture: the last part is no architecture
		{"zypper", "libopenssl3", "rpm", "libopenssl3", true},
		{"apk", "busybox", "apk", "busybox", true},
		{"pacman", "linux", "pacman", "linux", true},
		{"opkg", "libustream-mbedtls", "opkg", "libustream-mbedtls", true},
		{"pkg", "curl", "pkg", "curl", true},
		{"snap", "core22", "snap", "core22", true},
		{"flatpak", "org.gnome.Platform", "flatpak", "org.gnome.Platform", true},
		{"flatpak", "org.gnome.Platform//47", "flatpak", "org.gnome.Platform", true},
		{"flatpak", "org.gnome.Platform/x86_64/47", "flatpak", "org.gnome.Platform", true},
		{"container", "web", "", "", false},
		{"windows-update", "2026-10 Cumulative Update", "", "", false},
		{"winget", "Mozilla.Firefox", "", "", false},
		{"freebsd-update", "base system", "", "", false},
	} {
		kind, as, ok := installedAs(Update{Provider: c.provider, Name: c.name})
		if kind != c.kind || as != c.as || ok != c.ok {
			t.Errorf("an update of %s named %q is matched to %q %q (%v), want %q %q (%v)", c.provider, c.name, kind, as, ok, c.kind, c.as, c.ok)
		}
	}
	pending, apart := pendingFor([]Update{
		{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true},
		{Provider: "apt", Name: "held", Current: "1", Target: "2", Blocked: "held by the administrator"},
		{Provider: "apt", Name: "no-version"},
		{Provider: "apt", Name: "not-installed-yet", Target: "1"},
		{Provider: "container", Name: "web", Target: "sha256:1"},
	}, map[string]bool{softwareKey("apt", "curl"): true, softwareKey("apt", "held"): true, softwareKey("apt", "no-version"): true, softwareKey("apt", "bash"): true})
	if len(pending) != 2 || apart != 3 || pending[softwareKey("apt", "curl")] != (softwarePending{"apt|curl", "2", true, ""}) || pending[softwareKey("apt", "held")].Blocked == "" {
		t.Errorf("five updates were matched as %+v, with %d apart", pending, apart)
	}
}

// A device's list of what is installed says which packages have an update
// waiting, shows only those when asked, says how many updates are for
// nothing in the list, and makes a job of the ones that are ticked; the
// fleet's list is as it was; and whoever may not install is offered no
// tick.
func TestTheSoftwareOfADeviceSaysWhatHasAnUpdateWaiting(t *testing.T) {
	defer logReset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "pkg-01")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"hostname":"pkg-01","os":"linux","arch":"amd64","agent":"0.44.0","interval":3600,"providers":["dnf","container"],
"updates":[{"provider":"dnf","name":"openssl-libs.x86_64","current":"1:3.0.1-1.el9","target":"1:3.0.7-2.el9","security":true},
{"provider":"dnf","name":"tzdata.noarch","current":"2024a-1.el9","target":"2025b-1.el9"},
{"provider":"dnf","name":"kernel.x86_64","current":"5.14.0-70.el9","target":"5.14.0-503.el9","blocked":"held back by a policy"},
{"provider":"container","name":"web","current":"nginx:1.27 (aa11)","target":"sha256:22"}],
"software":[{"kind":"rpm","name":"openssl-libs","version":"1:3.0.1-1.el9"},{"kind":"rpm","name":"tzdata","version":"2024a-1.el9"},
{"kind":"rpm","name":"kernel","version":"5.14.0-70.el9"},{"kind":"rpm","name":"bash","version":"5.1.8-4.el9"},{"kind":"rpm","name":"zlib","version":"1.2.11-31.el9"}]}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report: %v %v", resp, err)
	}

	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	code, page := admin.get("/inventory/software?device=" + id)
	if code != 200 {
		t.Fatalf("the device's software: %d", code)
	}
	for what, want := range map[string]int{
		`name="item" value="dnf|openssl-libs.x86_64"`:    1, // ticked by the name the update goes by
		`name="item" value="dnf|tzdata.noarch"`:          1,
		`name="item" value="dnf|kernel.x86_64"`:          0, // held back: not offered
		`<span class="mono">1:3.0.7-2.el9</span>`:        1,
		`<span class="label danger">security fix</span>`: 1,
		`<span class="label warn">held back</span>`:      1,
		`<span class="meta">none</span>`:                 2, // bash and zlib
		`3 packages have`:                                1,
		`1 more update is for something that is not`:     1,
		`<button form="packages" class="primary" name="do" value="selected">Update the ticked</button>`: 1,
		`with an update waiting <span class="count">3</span>`:                                           1,
	} {
		if got := strings.Count(page, what); got != want {
			t.Errorf("the device's software has %q %d times, want %d", what, got, want)
		}
	}
	// Only those with an update waiting.
	_, page = admin.get("/inventory/software?device=" + id + "&pending=1")
	if strings.Count(page, `data-label="Update waiting"`) != 3 || strings.Contains(page, "<strong>bash</strong>") {
		t.Errorf("asked for those with an update waiting, the page lists %d and bash among them: %v", strings.Count(page, `data-label="Update waiting"`), strings.Contains(page, "<strong>bash</strong>"))
	}
	// The fleet's list says, for each package, on how many devices an
	// update waits that can be installed, and offers to update them all:
	// the held-back kernel is on none.
	_, page = admin.get("/inventory/software")
	for what, want := range map[string]int{
		`<a href="/patches?q=openssl-libs">on 1 device</a>`:                 1,
		`<a href="/patches?q=tzdata">on 1 device</a>`:                       1,
		`<a href="/patches?q=kernel">`:                                      0,
		`<input type="hidden" name="item" value="dnf|openssl-libs.x86_64">`: 1,
		`name="do" value="plan"`:                                            2,
		`type="checkbox" name="item"`:                                       0,
	} {
		if got := strings.Count(page, what); got != want {
			t.Errorf("the fleet's software has %q %d times, want %d", what, got, want)
		}
	}
	// "Update everywhere" hands the job form the devices that need it.
	code, form := admin.post("/patches/job", url.Values{"do": {"plan"}, "item": {"dnf|openssl-libs.x86_64"}})
	if code != 200 || !strings.Contains(form, "pkg-01") || !strings.Contains(form, "openssl-libs.x86_64") {
		t.Errorf("updating a package everywhere opened (%d) a job form with the device %v and the update %v", code, strings.Contains(form, "pkg-01"), strings.Contains(form, "openssl-libs.x86_64"))
	}
	// A viewer of the fleet's list is told how many, and offered no button.
	if _, page := s.account("val", "viewer").get("/inventory/software"); !strings.Contains(page, "on 1 device") || strings.Contains(page, "Update everywhere") {
		t.Errorf("a viewer's list of the fleet's software: the count %v, a button %v", strings.Contains(page, "on 1 device"), strings.Contains(page, "Update everywhere"))
	}
	// The ticked are made a job for this device, of those two updates.
	code, _ = admin.post("/devices/"+id+"/act", url.Values{"do": {"selected"}, "item": {"dnf|openssl-libs.x86_64", "dnf|tzdata.noarch"}})
	if code != 200 && code != 303 {
		t.Fatalf("updating the ticked: %d", code)
	}
	s.p.mu.Lock()
	var made *Job
	for _, j := range s.p.jobs {
		if len(j.Devices) == 1 && j.Devices[0] == id && j.Select.Mode == "manual" {
			made = j
		}
	}
	s.p.mu.Unlock()
	if made == nil || len(made.Select.Items) != 2 || made.Select.Items[0] != (Item{"dnf", "openssl-libs.x86_64"}) || made.Select.Items[1] != (Item{"dnf", "tzdata.noarch"}) {
		t.Errorf("the job made of the ticked packages: %+v", made)
	}
	// A viewer sees what waits and is offered nothing to tick.
	viewer := s.account("vic", "viewer")
	_, page = viewer.get("/inventory/software?device=" + id)
	if !strings.Contains(page, "1:3.0.7-2.el9") || strings.Contains(page, `name="item"`) || strings.Contains(page, "Update the ticked") {
		t.Errorf("a viewer's page of the device's software: the update shown %v, a tick %v, the button %v",
			strings.Contains(page, "1:3.0.7-2.el9"), strings.Contains(page, `name="item"`), strings.Contains(page, "Update the ticked"))
	}
	// The device's own page leads here.
	_, page = admin.get("/devices/" + id)
	if !strings.Contains(page, `href="/inventory/software?device=`+id+`">Packages <span class="count">5</span></a>`) {
		t.Errorf("the device's page has no way to its packages")
	}
}
