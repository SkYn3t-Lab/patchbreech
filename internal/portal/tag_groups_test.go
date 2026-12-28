// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A tag's name may say what kind of tag it is before one colon, and that
// is its group.
func TestATagsNameAndItsGroup(t *testing.T) {
	for name, want := range map[string]bool{
		"production": true, "site:berlin": true, "ring-1:canary.eu_west": true, "a": true, "a:b": true,
		"": false, ":berlin": false, "site:": false, "site:berlin:mitte": false, "Site:berlin": false, "site: berlin": false,
		"site/berlin": false, "-site": false, "site:-berlin": false,
		strings.Repeat("a", 40): true, strings.Repeat("a", 41): false, strings.Repeat("a", 20) + ":" + strings.Repeat("b", 20): false,
	} {
		if model.ValidTag(name) != want {
			t.Errorf("%q may be a tag's name: %v, and it should be %v", name, model.ValidTag(name), want)
		}
	}
	for name, want := range map[string]string{"production": "", "site:berlin": "site", "ring-1:canary": "ring-1"} {
		if got := tagGroup(name); got != want {
			t.Errorf("the group of %q is %q and should be %q", name, got, want)
		}
	}
}

// The Tags page is browsed a group at a time, searched, and cut where it
// would grow too long, and a tag in a group works wherever a tag does.
func TestTheTagsPageIsBrowsedByGroup(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, _, err := s.p.Enroll(tok, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 320; i++ {
		if err := s.p.SaveTag("test", Tag{Name: fmt.Sprintf("site:city-%03d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"ring:canary", "ring:broad", "production"} {
		if err := s.p.SaveTag("test", Tag{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.SaveTag("test", Tag{Name: "site:berlin:mitte"}); err == nil || !strings.Contains(err.Error(), "site:berlin") {
		t.Errorf("a name with two colons was taken, or refused without saying what a name may be: %v", err)
	}
	if err := s.p.SetDeviceTags("test", id, []string{"site:city-007", "ring:canary"}); err != nil {
		t.Fatal(err)
	}
	admin := s.account("the-admin", "admin")
	rows := func(page string) int { return strings.Count(page, `<td class="name"><span class="label pending">`) }
	// A new site has a tag of its own and the tags every portal starts with, 45 in no group.
	_, page := admin.get("/tags")
	if rows(page) != 300 || !strings.Contains(page, `<h1>Tags</h1><span class="count">383</span>`) || !strings.Contains(page, "The first 300 of 383 are shown") {
		t.Errorf("the whole page shows %d of 383 tags, and says it is cut: %v", rows(page), strings.Contains(page, "The first 300 of 383 are shown"))
	}
	for _, chip := range []string{
		`<a class="chip on" href="/tags">every tag <span class="count">383</span></a>`,
		`<a class="chip" href="/tags?group=site">site <span class="count">320</span></a>`,
		`<a class="chip" href="/tags?group=ring">ring <span class="count">2</span></a>`,
		`<a class="chip" href="/tags?group=-">in no group <span class="count">61</span></a>`,
	} {
		if !strings.Contains(page, chip) {
			t.Errorf("the page has no %s", chip)
		}
	}
	if strings.Index(page, ">site <span") > strings.Index(page, ">ring <span") {
		t.Error("the group with the most tags is not first")
	}
	_, page = admin.get("/tags?group=ring")
	if rows(page) != 2 || !strings.Contains(page, `<a class="chip on" href="/tags?group=ring">`) || !strings.Contains(page, `<a href="/?tag=ring%3acanary">1 device</a>`) || strings.Contains(page, "web-01") {
		t.Errorf("the group ring shows %d tags, and a count that leads to the device: %s", rows(page), page)
	}
	if _, page := admin.get("/tags?group=-"); rows(page) != 61 || !strings.Contains(page, ">production</span>") {
		t.Errorf("the tags in no group: %d", rows(page))
	}
	if _, page := admin.get("/tags?group=site&q=city-31"); rows(page) != 10 || strings.Contains(page, "are shown") || !strings.Contains(page, `name="group" value="site"`) {
		t.Errorf("a search within a group finds %d tags", rows(page))
	}
	if _, page := admin.get("/tags?q=city-007"); rows(page) != 1 || !strings.Contains(page, `<a href="/?tag=site%3acity-007">1 device</a>`) {
		t.Errorf("a search beyond the cut finds %d tags, with how many devices have it: %s", rows(page), page)
	}
	if _, page := admin.get("/tags?group=no-such-group"); rows(page) != 0 || !strings.Contains(page, "No tag matches.") {
		t.Errorf("a group that is not one shows %d tags", rows(page))
	}
	// A tag in a group narrows the Devices page and is deleted like any other.
	if _, page := admin.get("/?tag=site:city-007"); strings.Count(page, `<td class="name"><a href="/devices/`) != 1 {
		t.Error("the Devices page narrowed to a tag in a group does not show the one device that has it")
	}
	if status, _ := admin.post("/tags/ring:broad/delete", nil); status != 303 {
		t.Errorf("deleting a tag in a group: %d", status)
	}
	if _, page := admin.get("/tags?group=ring"); rows(page) != 1 {
		t.Errorf("after one of its two tags was deleted, the group ring shows %d", rows(page))
	}
}
