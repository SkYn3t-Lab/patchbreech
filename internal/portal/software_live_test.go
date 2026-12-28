// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// TestPgLiveStoreSoftwareCounts proves, on a real server, that the count of
// devices for each version of each package follows everything that can
// happen to a device's list: a first report, a list that names a version
// twice, a changed list, the same list again, an ended device, a report
// from an ended device, and a device whose access is given back. After
// each, the count is compared with one made afresh.
func TestPgLiveStoreSoftwareCounts(t *testing.T) {
	address := pgLiveDatabase(t)
	s := pgLiveStore(t, address)
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	agree := func(after string) {
		t.Helper()
		if err := s.commit(); err != nil {
			t.Fatalf("%s: %v", after, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var differing int
		if err := s.pool.QueryRow(ctx, softwareDisagree).Scan(&differing); err != nil {
			t.Fatalf("%s: %v", after, err)
		}
		if differing != 0 {
			t.Fatalf("%s: the count the database keeps differs from a fresh one in %d rows", after, differing)
		}
	}
	// names is the fleet's software as "name=version,version:devices".
	names := func(a softwareAsk) string {
		t.Helper()
		found, err := s.softwareNames(a)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range found.Rows {
			out = append(out, r.Name+"="+strings.Join(r.Versions, ",")+":"+string(rune('0'+r.On)))
		}
		return strings.Join(out, " ")
	}
	a := &Device{ID: "aaaaaaaaaaa1", Name: "alpha", Enrolled: time.Now()}
	b := &Device{ID: "aaaaaaaaaaa2", Name: "beta", Enrolled: time.Now()}
	c := &Device{ID: "aaaaaaaaaaa3", Name: "gamma", Enrolled: time.Now()}
	for _, d := range []*Device{a, b, c} {
		s.saveDevice(d)
	}
	apt := func(pairs ...string) []model.Package {
		var out []model.Package
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, model.Package{Kind: "apt", Name: pairs[i], Version: pairs[i+1]})
		}
		return out
	}
	// alpha names bash twice, and has two versions of one package.
	s.saveSoftware(a.ID, apt("curl", "1", "bash", "2", "bash", "2", "kernel", "5", "kernel", "6"))
	s.saveSoftware(b.ID, apt("curl", "1", "zlib", "1"))
	s.saveSoftware(c.ID, append(apt("Curl-dev", "2", "curl", "2"), model.Package{Kind: "snap", Name: "core", Version: "9"}))
	agree("first reports")
	if got, want := names(softwareAsk{}), "bash=2:1 core=9:1 curl=1,2:3 Curl-dev=2:1 kernel=5,6:2 zlib=1:1"; got != want {
		t.Errorf("after the first reports:\n  %s\nwant\n  %s", got, want)
	}
	found, err := s.softwareNames(softwareAsk{Query: "url", Kind: "apt", Limit: 1})
	if err != nil || found.Found != 2 || len(found.Rows) != 1 || found.Rows[0].Name != "curl" || found.Kinds["apt"] != 8 || found.Kinds["snap"] != 1 || found.Total != 9 {
		t.Errorf("a search with a kind and a limit: %+v %v", found, err)
	}
	// The devices a row's count stands for, by ID and in that order, of
	// the kind asked for and no other.
	if on, err := s.softwareOn("apt", "curl"); err != nil || found.Rows[0].On != 3 || len(on) != 3 || !sort.StringsAreSorted(on) || on[0] == on[1] || on[1] == on[2] {
		t.Errorf("the devices that have curl, in the order of their IDs: %v %v, and the row counts %d", on, err, found.Rows[0].On)
	}
	for _, none := range [][2]string{{"snap", "curl"}, {"apt", "cur"}, {"apt", ""}} {
		if on, err := s.softwareOn(none[0], none[1]); err != nil || len(on) != 0 {
			t.Errorf("the devices that have %s of the kind %s: %v %v", none[1], none[0], on, err)
		}
	}
	// The packages a rule is about, with the devices that have them: by a
	// pattern, without regard to case, of one kind or of any, and no more
	// than asked for.
	having := func(kind, pattern string, limit int) (string, bool) {
		t.Helper()
		lines, more, err := s.softwareHaving(kind, pattern, limit)
		if err != nil {
			t.Fatalf("the packages that fit %q: %v", pattern, err)
		}
		var out []string
		for _, l := range lines {
			out = append(out, l.Device+":"+l.Kind+"/"+l.Name+"="+l.Version)
		}
		sort.Strings(out)
		return strings.Join(out, " "), more
	}
	if got, more := having("apt", "*URL*", 100); got != "alpha:apt/curl=1 beta:apt/curl=1 gamma:apt/Curl-dev=2 gamma:apt/curl=2" || more {
		t.Errorf("the apt packages that fit *URL*: %s, more %v", got, more)
	}
	if got, _ := having("", "c?r*", 100); got != "alpha:apt/curl=1 beta:apt/curl=1 gamma:apt/Curl-dev=2 gamma:apt/curl=2 gamma:snap/core=9" {
		t.Errorf("the packages of any kind that fit c?r*: %s", got)
	}
	if got, _ := having("snap", "c*", 100); got != "gamma:snap/core=9" {
		t.Errorf("the snap packages that fit c*: %s", got)
	}
	if got, more := having("apt", "curl", 2); strings.Count(got, " ") != 1 || !more {
		t.Errorf("no more than two of the three devices that have curl: %s, more %v", got, more)
	}
	if got, more := having("", "100%_done", 100); got != "" || more {
		t.Errorf("a pattern with the database's own wildcards in it fits something: %s", got)
	}
	// The page of names after the first: the same count, the next name.
	found, err = s.softwareNames(softwareAsk{Query: "url", Kind: "apt", Limit: 1, From: 1})
	if err != nil || found.Found != 2 || len(found.Rows) != 1 || found.Rows[0].Name != "Curl-dev" {
		t.Errorf("the second page of a search: %+v %v", found, err)
	}
	if found, err = s.softwareNames(softwareAsk{Limit: 2, From: 4}); err != nil || found.Found != 6 || len(found.Rows) != 2 || found.Rows[0].Name != "kernel" || found.Rows[1].Name != "zlib" {
		t.Errorf("the last page of every name: %+v %v", found, err)
	}
	if found, err = s.softwareNames(softwareAsk{Limit: 2, From: 6}); err != nil || found.Found != 6 || len(found.Rows) != 0 {
		t.Errorf("a page beyond the last: %+v %v", found, err)
	}

	s.saveSoftware(a.ID, apt("curl", "2", "bash", "2", "kernel", "6"))
	agree("a changed list")
	if got, want := names(softwareAsk{Kind: "apt"}), "bash=2:1 curl=1,2:3 Curl-dev=2:1 kernel=6:1 zlib=1:1"; got != want {
		t.Errorf("after alpha's list changed:\n  %s\nwant\n  %s", got, want)
	}
	s.saveSoftware(a.ID, apt("curl", "2", "bash", "2", "kernel", "6"))
	agree("the same list again")

	b.Revoked = true
	s.saveDevice(b)
	agree("an ended device")
	if got, want := names(softwareAsk{Kind: "apt"}), "bash=2:1 curl=2:2 Curl-dev=2:1 kernel=6:1"; got != want {
		t.Errorf("after beta's access was ended:\n  %s\nwant\n  %s", got, want)
	}
	s.saveSoftware(b.ID, apt("zlib", "9", "curl", "2"))
	agree("a report from an ended device")
	if got := names(softwareAsk{Query: "zlib"}); got != "" {
		t.Errorf("an ended device's new list is counted: %s", got)
	}
	b.Revoked = false
	s.saveDevice(b)
	agree("access given back")
	if got, want := names(softwareAsk{Kind: "apt"}), "bash=2:1 curl=2:3 Curl-dev=2:1 kernel=6:1 zlib=9:1"; got != want {
		t.Errorf("after beta's access was given back:\n  %s\nwant\n  %s", got, want)
	}

	// Line by line, a few at a time, to the end: every package of every
	// device once, in the order of name, kind and device.
	var lines []string
	after := ""
	for pages := 0; ; pages++ {
		part, err := s.softwareLines(softwareAsk{Limit: 2}, after)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range part {
			lines = append(lines, l.Name+"/"+l.Device)
		}
		if len(part) < 2 {
			break
		}
		after = softwareCursor(part[len(part)-1])
		if pages > 20 {
			t.Fatal("the lines do not end")
		}
	}
	// The order is the server's own for text, which is not the same on
	// every server; what must hold is that each line comes once.
	sort.Strings(lines)
	if got, want := strings.Join(lines, " "), "Curl-dev/gamma bash/alpha core/gamma curl/alpha curl/beta curl/gamma kernel/alpha zlib/beta"; got != want {
		t.Errorf("every line, two at a time:\n  %s\nwant\n  %s", got, want)
	}
	if n, err := s.softwareMatches(softwareAsk{Query: "curl"}); err != nil || n != 4 {
		t.Errorf("how many packages on devices have curl in their name: %d %v", n, err)
	}
	if n, err := s.softwareMatches(softwareAsk{Query: "no-package-is-called-this"}); err != nil || n != 0 {
		t.Errorf("a name no package has: %d %v", n, err)
	}
	// A package with more versions than a row names: the row names the
	// first of them, says how many more there are, and counts them all.
	var many []model.Package
	for i := 0; i < softwareVersionsShown+5; i++ {
		many = append(many, model.Package{Kind: "apt", Name: "many-versions", Version: fmt.Sprintf("1.%02d", i)})
	}
	s.saveSoftware(b.ID, append(apt("curl", "1", "zlib", "1"), many...))
	agree("a package with many versions")
	found, err = s.softwareNames(softwareAsk{Query: "many-versions"})
	if err != nil || len(found.Rows) != 1 {
		t.Fatalf("the package with many versions: %+v %v", found, err)
	}
	if r := found.Rows[0]; len(r.Versions) != softwareVersionsShown || r.Versions[0] != "1.00" || r.Versions[softwareVersionsShown-1] != fmt.Sprintf("1.%02d", softwareVersionsShown-1) ||
		r.VersionsMore != 5 || r.VersionCount() != softwareVersionsShown+5 || r.On != softwareVersionsShown+5 {
		t.Errorf("a row of a package with %d versions names %d, says %d more and counts %d installs", softwareVersionsShown+5, len(r.Versions), r.VersionsMore, r.On)
	}
	if n := pgLiveCount(t, s, "SELECT versions * 1000 + installs FROM software_names WHERE kind = 'apt' AND name = 'many-versions'"); n != (softwareVersionsShown+5)*1001 {
		t.Errorf("the count by name of that package is %d versions and %d installs", n/1000, n%1000)
	}
	// Back to its list of before, the name is gone from the count too.
	s.saveSoftware(b.ID, apt("curl", "1", "zlib", "1"))
	agree("the package with many versions gone again")
	if n := pgLiveCount(t, s, "SELECT count(*) FROM software_names WHERE name = 'many-versions'"); n != 0 {
		t.Errorf("a package no device has any more still has %d rows in the count by name", n)
	}

	// The comparison all of the above rests on can say no. A count by name
	// put wrong by hand differs from the fresh one, as kept and as counted.
	pgLiveCount(t, s, "UPDATE software_names SET installs = installs + 1 WHERE kind = 'apt' AND name = 'curl' RETURNING 1")
	if n := pgLiveCount(t, s, softwareDisagree); n != 2 {
		t.Errorf("a count by name that is one too many differs in %d rows, where 2 were expected", n)
	}
	pgLiveCount(t, s, "UPDATE software_names SET installs = installs - 1 WHERE kind = 'apt' AND name = 'curl' RETURNING 1")
	// A count by version put wrong takes its count by name with it, so
	// both differ from the fresh ones.
	pgLiveCount(t, s, "UPDATE software_versions SET devices = devices + 1 WHERE kind = 'apt' AND name = 'zlib' AND version = '1' RETURNING 1")
	if n := pgLiveCount(t, s, softwareDisagree); n != 4 {
		t.Errorf("a count by version that is one too many differs in %d rows, where 4 were expected", n)
	}
	pgLiveCount(t, s, "UPDATE software_versions SET devices = devices - 1 WHERE kind = 'apt' AND name = 'zlib' AND version = '1' RETURNING 1")
	agree("the counts put right again")
}
