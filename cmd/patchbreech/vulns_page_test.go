// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestVulnLinesMatching(t *testing.T) {
	all := []vulnLine{
		{"CVE-2026-0003", "critical", []string{"OpenSSL", "libssl3"}, 4},
		{"CVE-2026-0002", "", []string{"curl"}, 9},
		{"CVE-2025-0001", "low", []string{"vim"}, 1},
	}
	ids := func(lines []vulnLine) string {
		var out []string
		for _, v := range lines {
			out = append(out, fmt.Sprintf("%s:%d", v.ID[9:], v.Waiting))
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		rating string
		only   map[string]bool
		q      string
		want   string
	}{
		{"", nil, "", "0003:4 0002:9 0001:1"},
		{"critical", nil, "", "0003:4"},
		{"not rated", nil, "", "0002:9"},
		{"moderate", nil, "", ""},
		{"", nil, "openssl", "0003:4"}, // the search is lower case, the name is not
		{"", nil, "cve-2025", "0001:1"},
		{"", nil, "ssl3 cu", ""}, // not across two names of one line's fixes... but across the space that joins them it would be
		{"", map[string]bool{"CVE-2026-0002": true, "CVE-2025-0001": true}, "", "0002:1 0001:1"},
		{"low", map[string]bool{"CVE-2026-0002": true, "CVE-2025-0001": true}, "", "0001:1"},
		{"", map[string]bool{}, "", ""},
	} {
		if got := ids(vulnLinesMatching(all, c.rating, c.only, c.q)); got != c.want {
			t.Errorf("rated %q, on %v, search %q: %q, want %q", c.rating, c.only, c.q, got, c.want)
		}
	}
	if all[1].Waiting != 9 {
		t.Error("asking about one device changed the lines that are kept")
	}
	// The page's order: the worst rated, then the most widespread, then the newest.
	mixed := []vulnLine{{"CVE-2025-0009", "low", nil, 5}, {"CVE-2026-0010", "critical", nil, 1}, {"CVE-2026-0002", "critical", nil, 1}, {"CVE-2024-0001", "critical", nil, 3}, {"CVE-2026-0001", "", nil, 50}}
	sortVulnLines(mixed)
	if got := ids(mixed); got != "0001:3 0010:1 0002:1 0009:5 0001:50" {
		t.Errorf("the order: %q", got)
	}
}

// The page names the first devices that wait for a fix and says when there
// are more; asked about one device, it names that one.
func TestTheVulnerabilitiesPageNamesWhoWaits(t *testing.T) {
	defer logReset()
	s := newSite(t)
	var first string
	for n := 0; n < 8; n++ {
		tok, _ := s.p.NewEnrolToken()
		name := fmt.Sprintf("host-%d", n)
		id, secret, err := s.p.Enrol(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			first = id
		}
		updates := []Update{{Provider: "apt", Name: "openssl", Current: "1", Target: "2", Security: true, Severity: "critical", CVEs: []string{"CVE-2031-0001"}}}
		if n == 0 {
			updates = append(updates, Update{Provider: "apt", Name: "curl", Current: "1", Target: "2", Security: true, Severity: "low", CVEs: []string{"CVE-2031-0002"}})
		}
		if err := s.p.Accept(id, secret, &Report{Hostname: name, OS: "linux", Arch: "amd64", Agent: "a", Providers: []string{"apt"}, Updates: updates}); err != nil {
			t.Fatal(err)
		}
	}
	v := s.account("the-viewer", "viewer")
	status, page := v.get("/vulnerabilities")
	if status != http.StatusOK {
		t.Fatalf("the page: %d", status)
	}
	row := func(page, cve string) string {
		_, after, found := strings.Cut(page, `id=`+cve+`"`)
		if !found {
			return ""
		}
		after, _, _ = strings.Cut(after, "</tr>")
		return after
	}
	wide := row(page, "CVE-2031-0001")
	if !strings.Contains(wide, `<span class="count">8</span>`) || strings.Count(wide, `<a href="/devices/`) != 6 || !strings.Contains(wide, "and more") {
		t.Errorf("a vulnerability eight devices wait for: %s", wide)
	}
	narrow := row(page, "CVE-2031-0002")
	if !strings.Contains(narrow, `<span class="count">1</span>`) || strings.Count(narrow, `<a href="/devices/`) != 1 || strings.Contains(narrow, "and more") || !strings.Contains(narrow, `<a href="/devices/`+first+`">host-0</a>`) {
		t.Errorf("a vulnerability one device waits for: %s", narrow)
	}
	if strings.Index(page, "CVE-2031-0001") > strings.Index(page, "CVE-2031-0002") {
		t.Error("the worse rated is not first")
	}
	// Asked about one device: both of its vulnerabilities, each naming it alone.
	_, page = v.get("/vulnerabilities?device=" + first)
	for _, cve := range []string{"CVE-2031-0001", "CVE-2031-0002"} {
		one := row(page, cve)
		if !strings.Contains(one, `<span class="count">1</span>`) || strings.Count(one, `<a href="/devices/`) != 1 || !strings.Contains(one, ">host-0</a>") || strings.Contains(one, "and more") {
			t.Errorf("%s asked about one device: %s", cve, one)
		}
	}
	if !strings.Contains(page, ">host-0</a> fixes") {
		t.Error("the page does not say which device it is about")
	}
	// A device with nothing waiting, and one there is not.
	tok, _ := s.p.NewEnrolToken()
	bare, _, err := s.p.Enrol(tok, "bare")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{bare, "no-such-device"} {
		if status, page := v.get("/vulnerabilities?device=" + id); status != 200 || strings.Contains(page, "CVE-20") || !strings.Contains(page, "Nothing matches.") {
			t.Errorf("asked about %s: %d", id, status)
		}
	}
}
