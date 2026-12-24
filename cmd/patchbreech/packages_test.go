// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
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
		kind, as, ok := installedAs(model.Update{Provider: c.provider, Name: c.name})
		if kind != c.kind || as != c.as || ok != c.ok {
			t.Errorf("an update of %s named %q is matched to %q %q (%v), want %q %q (%v)", c.provider, c.name, kind, as, ok, c.kind, c.as, c.ok)
		}
	}
	pending, apart := pendingFor([]model.Update{
		{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true},
		{Provider: "apt", Name: "held", Current: "1", Target: "2", Blocked: "held by the administrator"},
		{Provider: "apt", Name: "no-version"},
		{Provider: "apt", Name: "not-installed-yet", Target: "1"},
		{Provider: "container", Name: "web", Target: "sha256:1"},
	}, map[string]bool{softwareKey("apt", "curl"): true, softwareKey("apt", "held"): true, softwareKey("apt", "no-version"): true, softwareKey("apt", "bash"): true})
	if curl, held := pending[softwareKey("apt", "curl")], pending[softwareKey("apt", "held")]; len(pending) != 2 || apart != 3 ||
		len(curl) != 1 || curl[0] != (softwarePending{"apt|curl", "2", true, "", "curl"}) || len(held) != 1 || held[0].Blocked == "" {
		t.Errorf("five updates were matched as %+v, with %d apart", pending, apart)
	}
}

// twoBranches is a report of a device that has one runtime in two
// branches, both behind, an application in one branch, and an apt package
// of two architectures: the list of what is installed has one name for
// each, and each of the names has its updates.
const twoBranches = `{"hostname":"%s","os":"linux","arch":"amd64","agent":"0.68.0","interval":3600,"providers":["flatpak","apt"],
"updates":[{"provider":"flatpak","name":"org.example.App","current":"1.0","target":"1.1"},
{"provider":"flatpak","name":"org.example.Platform//23.08","current":"aaaaaaaaaaaa","target":"bbbbbbbbbbbb"},
{"provider":"flatpak","name":"org.example.Platform//24.08","current":"24.08.1","target":"24.08.2","security":true},
{"provider":"apt","name":"libc6","current":"2.39-1","target":"2.39-2"},
{"provider":"apt","name":"libc6:i386","current":"2.39-1","target":"2.39-2","blocked":"held back by a policy"}],
"software":[{"kind":"flatpak","name":"org.example.App","version":"1.0"},{"kind":"flatpak","name":"org.example.Platform"},
{"kind":"flatpak","name":"org.example.Platform","version":"24.08.1"},{"kind":"apt","name":"libc6","version":"2.39-1"}]}`

// A package whose name stands for several things that are updated apart,
// as a flatpak installed in two branches is, has every one of its updates
// on the device's list, each under its own name with its own tick, and on
// the fleet's list each with its own count of devices and its own button
// beside the one for all of them. Before, one of the two was shown and
// the other could not be chosen. A package with one update is as it was.
func TestEveryBranchOfAFlatpakHasItsOwnUpdate(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	report := func(name, body string) string {
		tok, _ := s.p.NewEnrollToken()
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(fmt.Sprintf(body, name)))
		req.Header.Set("Authorization", "Bearer "+id+"."+secret)
		req.Header.Set("Content-Type", "application/json")
		if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
			t.Fatalf("the report of %s: %v %v", name, resp, err)
		}
		return id
	}
	both := report("fp-01", twoBranches)
	// A second device has the runtime in the newer branch alone, and so
	// names its update by the ID.
	report("fp-02", `{"hostname":"%s","os":"linux","arch":"amd64","agent":"0.68.0","interval":3600,"providers":["flatpak"],
"updates":[{"provider":"flatpak","name":"org.example.Platform","current":"24.08.1","target":"24.08.2"}],
"software":[{"kind":"flatpak","name":"org.example.Platform","version":"24.08.1"}]}`)

	pending, apart := pendingFor([]model.Update{
		{Provider: "flatpak", Name: "org.example.App", Current: "1.0", Target: "1.1"},
		{Provider: "flatpak", Name: "org.example.Platform//23.08", Current: "aaaaaaaaaaaa", Target: "bbbbbbbbbbbb"},
		{Provider: "flatpak", Name: "org.example.Platform//24.08", Current: "24.08.1", Target: "24.08.2", Security: true},
		{Provider: "apt", Name: "libc6", Target: "2.39-2"},
	}, map[string]bool{softwareKey("flatpak", "org.example.App"): true, softwareKey("flatpak", "org.example.Platform"): true, softwareKey("apt", "libc6"): true})
	if got := pending[softwareKey("flatpak", "org.example.Platform")]; apart != 0 || len(pending) != 3 || len(got) != 2 ||
		got[0] != (softwarePending{"flatpak|org.example.Platform//23.08", "bbbbbbbbbbbb", false, "", "org.example.Platform//23.08"}) ||
		got[1] != (softwarePending{"flatpak|org.example.Platform//24.08", "24.08.2", true, "", "org.example.Platform//24.08"}) {
		t.Errorf("the updates of a runtime in two branches: %+v, of %d packages, %d apart", got, len(pending), apart)
	}

	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	_, page := admin.get("/inventory/software?device=" + both)
	for what, want := range map[string]int{
		`<strong>org.example.Platform</strong>`: 1, // one package, as the list of what is installed has it
		`<div><input form="packages" type="checkbox" name="item" value="flatpak|org.example.Platform//23.08" aria-label="Choose org.example.Platform//23.08"> <strong>org.example.Platform//23.08</strong> <span class="mono">bbbbbbbbbbbb</span></div>`:                                           1,
		`<div><input form="packages" type="checkbox" name="item" value="flatpak|org.example.Platform//24.08" aria-label="Choose org.example.Platform//24.08"> <strong>org.example.Platform//24.08</strong> <span class="mono">24.08.2</span> <span class="label danger">security fix</span></div>`: 1,
		`<td class="tick"><input form="packages" type="checkbox" name="item" value="flatpak|org.example.App" aria-label="Choose org.example.App"></td>`:                                                                                                                                            1, // one update: as it was
		`<td class="tick"></td>`:             2, // the two packages with several updates have their ticks beside each
		`name="item" value="apt|libc6"`:      1,
		`name="item" value="apt|libc6:i386"`: 0, // held back: named, and not offered
		`<div><strong>libc6:i386</strong> <span class="mono">2.39-2</span> <span class="label warn">held back</span>`: 1,
		`3 packages have`: 1,
		`with an update waiting <span class="count">3</span>`: 1,
	} {
		if got := strings.Count(page, what); got != want {
			t.Errorf("the device's software has %q %d times, want %d", what, got, want)
		}
	}
	// One branch ticked is a job of that branch alone.
	if code, _ := admin.post("/devices/"+both+"/act", url.Values{"do": {"selected"}, "item": {"flatpak|org.example.Platform//23.08"}}); code != 200 && code != 303 {
		t.Fatalf("updating the ticked branch: %d", code)
	}
	s.p.mu.Lock()
	var made *Job
	for _, j := range s.p.jobs {
		if len(j.Devices) == 1 && j.Devices[0] == both && j.Select.Mode == "manual" {
			made = j
		}
	}
	s.p.mu.Unlock()
	if made == nil || len(made.Select.Items) != 1 || made.Select.Items[0] != (model.Item{Provider: "flatpak", Name: "org.example.Platform//23.08"}) {
		t.Errorf("the job made of one ticked branch: %+v", made)
	}

	// The fleet: two devices are behind on the runtime, one of them in two
	// branches; each name says how many devices it waits on.
	_, page = admin.get("/inventory/software")
	for what, want := range map[string]int{
		`<a href="/patches?q=org.example.Platform">by 3 names</a>`:                      1, // no number: a device may wait for two of them
		`<div><strong>org.example.Platform</strong> <a href="/patches?q=`:               1,
		`<div><strong>org.example.Platform//23.08</strong> <a href="/patches?q=`:        1,
		`<div><strong>org.example.Platform//24.08</strong> <a href="/patches?q=`:        1,
		`<input type="hidden" name="item" value="flatpak|org.example.Platform//23.08">`: 2, // among all of them, and by itself
		`<a href="/patches?q=org.example.App">on 1 device</a>`:                          1,
		`">on 1 device</a>`:                   5, // the three names of the runtime, each its own, and the two packages of one name
		`<strong>org.example.App</strong> <a`: 0, // one name: the package's own button is its button
		`<strong>libc6:i386</strong> <a`:      0, // held back: nothing to install
		`Update this one</button>`:            3,
		`Update everywhere</button>`:          3,
	} {
		if got := strings.Count(page, what); got != want {
			t.Errorf("the fleet's software has %q %d times, want %d", what, got, want)
		}
	}
	// One branch's button opens the job form with the one device that has
	// that branch behind, and with that update alone.
	code, form := admin.post("/patches/job", url.Values{"do": {"plan"}, "item": {"flatpak|org.example.Platform//23.08"}})
	if code != 200 || !strings.Contains(form, "Install 1 chosen update on 1 device") || !strings.Contains(form, "org.example.Platform//23.08") || strings.Contains(form, "org.example.Platform//24.08") {
		t.Errorf("updating one branch everywhere opened (%d) a job form: for one device %v, the branch %v, the other branch %v", code,
			strings.Contains(form, "Install 1 chosen update on 1 device"), strings.Contains(form, "org.example.Platform//23.08"), strings.Contains(form, "org.example.Platform//24.08"))
	}
	// The button for all of them takes both devices and all three names.
	if code, form := admin.post("/patches/job", url.Values{"do": {"plan"}, "item": {"flatpak|org.example.Platform", "flatpak|org.example.Platform//23.08", "flatpak|org.example.Platform//24.08"}}); code != 200 || !strings.Contains(form, "Install 3 chosen updates on 2 devices") {
		t.Errorf("updating every branch everywhere opened (%d) a job form for three updates on two devices: %v", code, strings.Contains(form, "Install 3 chosen updates on 2 devices"))
	}
	if _, page := s.account("val", "viewer").get("/inventory/software"); !strings.Contains(page, "<strong>org.example.Platform//23.08</strong> <a href=\"/patches?q=") || strings.Contains(page, "Update this one") {
		t.Errorf("a viewer's list of the fleet's software: each branch's count %v, a button %v", strings.Contains(page, "<strong>org.example.Platform//23.08</strong> <a href=\"/patches?q="), strings.Contains(page, "Update this one"))
	}
}

// A device's list of what is installed says which packages have an update
// waiting, shows only those when asked, says how many updates are for
// nothing in the list, and makes a job of the ones that are ticked; the
// fleet's list is as it was; and whoever may not install is offered no
// tick.
func TestTheSoftwareOfADeviceSaysWhatHasAnUpdateWaiting(t *testing.T) {
	defer logs.Reset()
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
	if made == nil || len(made.Select.Items) != 2 || made.Select.Items[0] != (model.Item{Provider: "dnf", Name: "openssl-libs.x86_64"}) || made.Select.Items[1] != (model.Item{Provider: "dnf", Name: "tzdata.noarch"}) {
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

// A row stays a few lines however many branches of one ID are installed:
// the first few updates are named, each with its tick or its button, and
// the row says how many more there are and where they are.
func TestARowOfSoftwareNamesAFewUpdatesAndCountsTheRest(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "fp-many")
	if err != nil {
		t.Fatal(err)
	}
	var updates []string
	for branch := 1; branch <= severalShown+2; branch++ {
		updates = append(updates, fmt.Sprintf(`{"provider":"flatpak","name":"org.example.Platform//2%d.08","current":"a","target":"b"}`, branch))
	}
	body := `{"hostname":"fp-many","os":"linux","arch":"amd64","agent":"0.68.0","interval":3600,"providers":["flatpak"],
"updates":[` + strings.Join(updates, ",") + `],"software":[{"kind":"flatpak","name":"org.example.Platform"}]}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report: %v %v", resp, err)
	}
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	_, page := admin.get("/inventory/software?device=" + id)
	if ticks, more := strings.Count(page, `type="checkbox" name="item" value="flatpak|org.example.Platform//`), strings.Count(page, `and 2 more names, on <a href="/devices/`+id+`">the device's own page</a>`); ticks != severalShown || more != 1 {
		t.Errorf("the device's row of a package with %d updates has %d ticks and says how many more %d times, want %d and once", severalShown+2, ticks, more, severalShown)
	}
	_, page = admin.get("/inventory/software")
	if named, more := strings.Count(page, `<div><strong>org.example.Platform//`), strings.Count(page, `and 2 more names, on <a href="/patches?q=org.example.Platform">the Patches page</a>`); named != severalShown || more != 1 {
		t.Errorf("the fleet's row of a package with %d updates names %d and says how many more %d times, want %d and once", severalShown+2, named, more, severalShown)
	}
	// The button for the package still takes every one of them.
	if all := strings.Count(page, `<input type="hidden" name="item" value="flatpak|org.example.Platform//`); all != 2*severalShown+2 {
		t.Errorf("the fleet's row carries %d items, want every update once and the named ones once more: %d", all, 2*severalShown+2)
	}
}

// A report that names one update twice is taken in with it once: the
// higher version where the kind's versions can be ordered, the one listed
// last where they cannot, in the place of the first. One line of the log
// names the device and the update.
func TestAReportHoldsAnUpdateOnce(t *testing.T) {
	defer logs.Reset()
	dir := filepath.Join(t.TempDir(), "logs")
	if err := logs.Setup("portal", "warn", dir, 90); err != nil {
		t.Fatal(err)
	}
	got := onceEach("web-01", []model.Update{
		{Provider: "apt", Name: "kernel", Target: "6.8.0-45.45"},
		{Provider: "apt", Name: "curl", Target: "8.5.0-2"},
		{Provider: "apt", Name: "kernel", Target: "6.8.0-110.110"}, // higher, though it sorts lower as text
		{Provider: "apt", Name: "kernel", Target: "6.8.0-60.63"},
		{Provider: "dnf", Name: "kernel", Target: "5.14.0-503.el9"}, // another kind: another update
		{Provider: "snap", Name: "core22", Target: "b"},
		{Provider: "snap", Name: "core22", Target: "a"}, // no ordering: the last listed
	})
	want := []model.Update{
		{Provider: "apt", Name: "kernel", Target: "6.8.0-110.110"},
		{Provider: "apt", Name: "curl", Target: "8.5.0-2"},
		{Provider: "dnf", Name: "kernel", Target: "5.14.0-503.el9"},
		{Provider: "snap", Name: "core22", Target: "a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("a report with updates named twice is kept as\n%+v, want\n%+v", got, want)
	}
	said := ""
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(dir, f.Name()))
		said += string(b)
	}
	if strings.Count(said, "named an update more than once") != 1 || !strings.Contains(said, "web-01") || !strings.Contains(said, "apt kernel") || !strings.Contains(said, "snap core22") {
		t.Errorf("the log of a report with updates named twice: %q", said)
	}
	if same := onceEach("web-01", want); !reflect.DeepEqual(same, want) {
		t.Errorf("a report with each update once is changed: %+v", same)
	}
}

// repeated is whether a list names an update, by its kind and name, twice.
func repeated(updates []model.Update) bool {
	seen := map[model.Item]bool{}
	for _, u := range updates {
		if seen[model.Item{Provider: u.Provider, Name: u.Name}] {
			return true
		}
		seen[model.Item{Provider: u.Provider, Name: u.Name}] = true
	}
	return false
}

// A backup made by a portal that kept a report as it came may hold a list
// with one update twice. Read in to be restored, the list has it once.
func TestABackupIsReadWithEachUpdateOnce(t *testing.T) {
	defer logs.Reset()
	d := &Device{ID: "aaaaaaaaaaaa", SecretHash: "x", Name: "web-01", Enrolled: time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC),
		Report: &model.Report{Hostname: "web-01", OS: "linux", Updates: []model.Update{
			{Provider: "apt", Name: "kernel", Target: "6.8.0-45.45"}, {Provider: "apt", Name: "curl", Target: "8.5.0-2"}, {Provider: "apt", Name: "kernel", Target: "6.8.0-110.110"}}}}
	device, err := json.Marshal(map[string]*Device{"device": d})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "b")
	os.WriteFile(file, []byte(strings.Join([]string{
		`{"patchbreech_backup":1,"program":"0.34.0","schema":1,"made":"2026-10-07T21:59:59Z"}`,
		`{"portal":{"admin_hash":"aa","enrol_tokens":null,"seeded":true,"settings":{}}}`,
		string(device), `{"end":{"lines":2}}`}, "\n")+"\n"), 0o600)
	e, err := readBackup(file)
	if err != nil {
		t.Fatal(err)
	}
	got := e.Devices["aaaaaaaaaaaa"]
	if got == nil || got.Report == nil || len(got.Report.Updates) != 2 || repeated(got.Report.Updates) || got.Report.Updates[0].Target != "6.8.0-110.110" {
		t.Errorf("the device of a backup whose list named an update twice: %+v", got)
	}
	if n := e.counts()["device_updates"]; n != 2 {
		t.Errorf("the backup counts %d pending updates, want the 2 that are written", n)
	}
}

// The same of a data directory of an earlier version, read in to be moved
// into a database.
func TestADataDirectoryIsReadWithEachUpdateOnce(t *testing.T) {
	defer logs.Reset()
	dir := sampleDataDir(t)
	files, _ := filepath.Glob(filepath.Join(dir, "devices", "*.json"))
	changed := ""
	for _, file := range files {
		var d Device
		b, _ := os.ReadFile(file)
		if json.Unmarshal(b, &d) != nil || d.Report == nil || len(d.Report.Updates) == 0 || repeated(d.Report.Updates) {
			continue
		}
		again := d.Report.Updates[0]
		again.Target += "-later"
		d.Report.Updates = append(d.Report.Updates, again)
		b, _ = json.Marshal(&d)
		os.WriteFile(file, b, 0o600)
		changed = d.ID
		break
	}
	if changed == "" {
		t.Fatal("the sample has no device with a pending update to name twice")
	}
	e, _, err := readDataDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id, d := range e.Devices {
		if d.Report != nil && repeated(d.Report.Updates) {
			t.Errorf("the device %s is read with an update named twice: %+v", id, d.Report.Updates)
		}
	}
	if d := e.Devices[changed]; d == nil || d.Report == nil || len(d.Report.Updates) == 0 {
		t.Errorf("the device whose list named an update twice lost its list: %+v", d)
	}
}

// The sample data directory, which the store's own tests move into a real
// database, has a device whose file names apt curl twice. What is read in
// for it is what those tests then expect to find: its three updates, in
// the order of the file, the one named twice where it first stood. And a
// list with nothing named twice is the list itself, not a copy of it.
func TestTheSampleDeviceIsReadWithItsRepeatOnce(t *testing.T) {
	defer logs.Reset()
	e, _, err := readDataDir(sampleDataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	var web *Device
	for _, d := range e.Devices {
		if d.Name == "web-01" {
			web = d
		}
	}
	if web == nil || web.Report == nil {
		t.Fatalf("the sample has no web-01 with a report: %+v", web)
	}
	var names []string
	for _, u := range web.Report.Updates {
		names = append(names, u.Provider+" "+u.Name)
	}
	if want := []string{"apt openssl", "apt curl", "container paste"}; !reflect.DeepEqual(names, want) {
		t.Errorf("web-01 is read with the updates %q, want %q", names, want)
	}
	if n := e.counts()["device_updates"]; n < 3 {
		t.Errorf("the sample counts %d pending updates", n)
	}
	for _, list := range [][]model.Update{nil, {}, {{Provider: "apt", Name: "curl", Target: "2"}, {Provider: "apt", Name: "curl:i386", Target: "2"}}} {
		got := onceEach("web-01", list)
		if (got == nil) != (list == nil) || len(got) != len(list) || (len(list) > 0 && &got[0] != &list[0]) {
			t.Errorf("a list with nothing named twice came back as another: %#v for %#v", got, list)
		}
	}
}

// The Software page and the Patches page say one number for an update,
// and it is the devices: a device that reports one name at two versions
// holds it once, both pages say "1 device" for it, and the list each
// leads to is that one device.
func TestSoftwareAndPatchesCountDevices(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "twice-01")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"hostname":"twice-01","os":"linux","arch":"amd64","agent":"0.70.0","interval":3600,"providers":["apt"],
"updates":[{"provider":"apt","name":"linux-image-generic","current":"1","target":"6.8.0-45.45"},{"provider":"apt","name":"linux-image-generic","current":"1","target":"6.8.0-110.110"}],
"software":[{"kind":"apt","name":"linux-image-generic","version":"1"}]}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report: %v %v", resp, err)
	}
	s.p.mu.Lock()
	held := *s.p.devices[id]
	s.p.mu.Unlock()
	whole := *s.p.listed(&held)
	kept := whole.pending()
	if len(kept) != 1 || kept[0].Target != "6.8.0-110.110" {
		t.Fatalf("the device holds %+v, want the one update at its higher version", kept)
	}
	if behind, lines := behindOf([]Device{whole}), patchesOf([]Device{whole}).Lines; len(lines) != 1 || lines[0].Needed != 1 ||
		behind[softwareKey("apt", "linux-image-generic")] == nil || behind[softwareKey("apt", "linux-image-generic")].Devices != 1 {
		t.Errorf("counted from the lists: %d lines on the Patches page, %+v on the Software page", len(lines), behind[softwareKey("apt", "linux-image-generic")])
	}
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	_, software := admin.get("/inventory/software?q=linux-image-generic")
	if !strings.Contains(software, `<a href="/patches?q=linux-image-generic">on 1 device</a>`) {
		t.Errorf("the Software page does not say the update waits on 1 device")
	}
	_, patches := admin.get("/patches?q=linux-image-generic")
	link := regexp.MustCompile(`<a href="(/\?of=update:[^"]*linux-image-generic[^"]*)">1 device</a>`).FindAllStringSubmatch(patches, -1)
	if len(link) != 1 || strings.Contains(patches, "6.8.0-45.45") {
		t.Fatalf("the Patches page has %d lines of 1 device for the update, and the lower version %v", len(link), strings.Contains(patches, "6.8.0-45.45"))
	}
	if _, devices := admin.get(html.UnescapeString(link[0][1])); !strings.Contains(devices, "twice-01") || strings.Contains(devices, "pkg-01") {
		t.Errorf("the devices the Patches page leads to: twice-01 %v", strings.Contains(devices, "twice-01"))
	}
	if _, devices := admin.get("/?of=software:apt|linux-image-generic"); !strings.Contains(devices, "twice-01") {
		t.Errorf("the devices the Software page leads to do not include twice-01")
	}
}

// behindWatched is a store that notes which packages the Software page
// asks about, and can be told to fail as a database does when the count
// takes longer than it may.
type behindWatched struct {
	store
	asked [][]softwareName
	fail  bool
}

func (s *behindWatched) softwareBehind(names []softwareName) (map[string]*softwareBehind, error) {
	s.asked = append(s.asked, names)
	if s.fail {
		return nil, errors.New("canceling statement due to user request")
	}
	return s.store.softwareBehind(names)
}

// The fleet's Software page asks how many devices an update waits on for
// the packages it is about to show and for no others, at every view, so
// what it costs does not grow with the fleet. When that count cannot be
// read in time the page is still a page: the list is complete, the column
// says it was not read, and the page says why.
func TestTheFleetsSoftwareAsksOnlyAboutItsOwnPage(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "pkg-02")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"hostname":"pkg-02","os":"linux","arch":"amd64","agent":"0.70.0","interval":3600,"providers":["apt"],
"updates":[{"provider":"apt","name":"curl","current":"1","target":"2"},{"provider":"apt","name":"zlib1g","current":"1","target":"2"}],
"software":[{"kind":"apt","name":"curl","version":"1"},{"kind":"apt","name":"zlib1g","version":"1"},{"kind":"apt","name":"bash","version":"5"}]}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("the report: %v %v", resp, err)
	}
	watched := &behindWatched{store: s.p.store}
	s.p.store = watched
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})

	_, page := admin.get("/inventory/software?q=url")
	if len(watched.asked) != 1 || len(watched.asked[0]) != 1 || watched.asked[0][0] != (softwareName{"apt", "curl"}) {
		t.Errorf("a page of one name asked about %v", watched.asked)
	}
	if !strings.Contains(page, `<a href="/patches?q=curl">on `) {
		t.Errorf("the page of one name has no count for it")
	}
	admin.get("/inventory/software")
	admin.get("/inventory/software")
	if len(watched.asked) != 3 || len(watched.asked[2]) != 4 {
		t.Errorf("each view asks afresh, about the names on it: %v", watched.asked)
	}
	// One device's list asks nothing of the fleet.
	admin.get("/inventory/software?device=" + id)
	if len(watched.asked) != 3 {
		t.Errorf("a device's list asked about the fleet: %v", watched.asked)
	}

	watched.fail = true
	code, page := admin.get("/inventory/software")
	for what, want := range map[string]int{
		`The devices each update waits on could not be read just now`: 1,
		`<strong>curl</strong>`:              1,
		`<strong>bash</strong>`:              1,
		`<span class="meta">not read</span>`: 4,
		`<span class="meta">none</span>`:     0,
		`Update everywhere`:                  0,
	} {
		if got := strings.Count(page, what); code != 200 || got != want {
			t.Errorf("with the count not read the page (%d) has %q %d times, want %d", code, what, got, want)
		}
	}
}
