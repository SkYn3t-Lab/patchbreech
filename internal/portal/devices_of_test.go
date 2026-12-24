// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package portal

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A count on another page leads to the Devices page, which shows exactly
// the devices the count stands for, says which they are, and carries that
// to its spreadsheet and to what is done with all that match.
func TestACountLeadsToItsDevices(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for n := 0; n < 3; n++ {
		tok, _ := s.p.NewEnrollToken()
		name := fmt.Sprintf("host-%d", n)
		id, secret, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		r := &model.Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}}
		if n == 0 {
			r.Updates = []model.Update{{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2031-0001"}}}
		}
		if n < 2 {
			r.Software = []model.Package{{Kind: "apt", Name: "curl", Version: fmt.Sprint(n)}, {Kind: "apt", Name: "only-" + name, Version: "1"}}
		}
		if err := s.p.Accept(id, secret, r); err != nil {
			t.Fatal(err)
		}
	}
	// A site starts with devices of its own, which have no software, wait
	// for nothing and report no security settings either.
	var every []string
	for _, d := range s.p.Devices() {
		every = append(every, d.Name)
	}
	sort.Strings(every)
	names := func(set map[string]bool) string {
		var out []string
		for _, d := range s.p.Devices() {
			if set[d.ID] {
				out = append(out, d.Name)
			}
		}
		if len(out) != len(set) {
			out = append(out, fmt.Sprintf("and %d nobody knows", len(set)-len(out)))
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	for _, c := range []struct{ of, devices, words string }{
		{"cve:CVE-2031-0001", "host-0", "waiting for a fix of CVE-2031-0001"},
		{"cve:CVE-2031-9999", "", "waiting for a fix of CVE-2031-9999"},
		{"update:apt|openssl|2", "host-0", "needing openssl 2"},
		{"update:apt|openssl|3", "", "needing openssl 3"},
		{"software:apt|curl", "host-0 host-1", "with curl installed"},
		{"software:rpm|curl", "", "with curl installed"},
		{"no-settings", strings.Join(every, " "), "reporting no security settings"},
	} {
		set, words, ok := s.p.devicesOf(c.of)
		if !ok || names(set) != c.devices || words != c.words {
			t.Errorf("the devices of %s: %q, said as %q, known %v; want %q, said as %q", c.of, names(set), words, ok, c.devices, c.words)
		}
	}
	for _, of := range []string{"", "cve:", "update:apt", "update:apt||2", "software:apt|", "software:curl", "no-settings:x", "setting:failed|", "setting:broken|ssh-kex", "setting:ssh-kex", "tag:x", "everything"} {
		if _, _, ok := s.p.devicesOf(of); ok {
			t.Errorf("the filter %q is taken for one that names devices", of)
		}
	}

	admin := s.account("the-admin", "admin")
	shown := func(page string) string {
		var out []string
		for name, id := range ids {
			if strings.Contains(page, `<td class="name"><a href="/devices/`+id+`">`+name+`</a></td>`) {
				out = append(out, name)
			}
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	of := "software:apt|curl"
	status, page := admin.get("/?of=" + url.QueryEscape(of))
	if status != 200 || shown(page) != "host-0 host-1" {
		t.Fatalf("the Devices page of the devices with curl: %d, showing %q", status, shown(page))
	}
	for _, want := range []string{
		`<span class="chip on">with curl installed</span>`,
		fmt.Sprintf(`<a class="chip" href="/">Show all %d</a>`, len(every)),
		`these 2 as a spreadsheet`,
		`All 2 that match, not only the ones ticked`,
		`<input type="hidden" name="of" value="software:apt|curl">`,
		`/devices.csv?of=` + url.QueryEscape(of),
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page of the devices with curl lacks %q", want)
		}
	}
	// Searched within, it is still those devices and no others.
	if _, page := admin.get("/?q=host-1&of=" + url.QueryEscape(of)); shown(page) != "host-1" {
		t.Errorf("searched within the devices with curl: %q", shown(page))
	}
	if _, page := admin.get("/?q=host-2&of=" + url.QueryEscape(of)); shown(page) != "" {
		t.Errorf("a device without curl is found among the devices with curl: %q", shown(page))
	}
	// A filter nobody knows is left out, and says nothing.
	if _, page := admin.get("/?of=no-such-kind"); shown(page) != "host-0 host-1 host-2" || strings.Contains(page, `name="of" value="no-such-kind"`) || strings.Contains(page, `<span class="chip on">`) {
		t.Errorf("a filter nobody knows: %q", shown(page))
	}
	// The spreadsheet holds the same devices.
	_, sheet := admin.get("/devices.csv?of=" + url.QueryEscape(of))
	if strings.Count(sheet, "host-") != 2 || strings.Contains(sheet, "host-2") {
		t.Errorf("the spreadsheet of the devices with curl:\n%s", sheet)
	}
	// What is done with all that match is done with those devices alone.
	if err := s.p.SaveTag("test", Tag{Name: "has:curl"}); err != nil {
		t.Fatal(err)
	}
	if status, body := admin.post("/devices/do", url.Values{"do": {"tag-on"}, "name": {"has:curl"}, "every": {"1"}, "of": {of}}); status != 303 {
		t.Fatalf("tagging all that match: %d %s", status, body)
	}
	var tagged []string
	for _, d := range s.p.Devices() {
		if strings.Join(d.ManualTags, " ") == "has:curl" {
			tagged = append(tagged, d.Name)
		}
	}
	sort.Strings(tagged)
	if got := strings.Join(tagged, " "); got != "host-0 host-1" {
		t.Errorf("tagging all the devices with curl tagged %q", got)
	}

	// An API key made for devices chosen by name says how many, and the
	// count leads to them; a key for a tag leads to the tag's devices.
	chosen, err := s.p.NewAPIKey("the-admin", "two hosts", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesChosen, IDs: []string{ids["host-0"], ids["host-2"]}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.p.NewAPIKey("the-admin", "the curl hosts", "", KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesTagged, Tags: []string{"has:curl"}}); err != nil {
		t.Fatal(err)
	}
	keyID := strings.Split(chosen, "_")[1]
	_, account := admin.get("/account")
	for _, want := range []string{`<a href="/?of=key%3a` + keyID + `">only 2 chosen devices</a>`, `devices tagged <a href="/?tag=has%3acurl">has:curl</a>`} {
		if !strings.Contains(account, want) {
			t.Errorf("the account page lacks %s", want)
		}
	}
	if strings.Contains(account, ">host-0<") || strings.Contains(account, "only host-0") {
		t.Error("the account page names a key's devices")
	}
	if _, page := admin.get("/?of=key:" + keyID); shown(page) != "host-0 host-2" || !strings.Contains(page, `<span class="chip on">chosen for the API key two hosts</span>`) {
		t.Errorf("the devices of a key: %q", shown(page))
	}
	if _, _, ok := s.p.devicesOf("key:no-such-key"); ok {
		t.Error("a key nobody has is taken for one that names devices")
	}

	// Each page that counts devices leads here, and names none of them.
	for path, link := range map[string]string{
		"/vulnerabilities":    `<a href="/?of=cve:CVE-2031-0001">1 device</a>`,
		"/patches":            `<a href="/?of=update:apt|openssl|2">1 device</a>`,
		"/inventory/software": `<a href="/?of=software:apt|curl">2 devices</a>`,
		"/security-settings":  fmt.Sprintf(`<a href="/?of=no-settings">%d devices report no security settings</a>`, len(every)),
	} {
		status, page := admin.get(path)
		if status != 200 || !strings.Contains(page, link) {
			t.Errorf("%s (%d) lacks %s", path, status, link)
		}
		if strings.Contains(page, ">host-0</a>") {
			t.Errorf("%s names a device beside its count", path)
		}
	}
}
