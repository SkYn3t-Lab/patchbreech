// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// A list is cut into pages, each of which knows the one before and the
// one after and keeps whatever else the address asked.
func TestTurnCutsAListIntoPages(t *testing.T) {
	rows := make([]int, 25)
	for i := range rows {
		rows[i] = i
	}
	for _, c := range []struct {
		address        string
		first, last    int
		previous, next string
	}{
		{"/list", 0, 9, "", "/list?from=10"},
		{"/list?q=a+b&from=10", 10, 19, "/list?q=a+b", "/list?from=20&q=a+b"},
		{"/list?from=20", 20, 24, "/list?from=10", ""},
		{"/list?from=5", 5, 14, "/list", "/list?from=15"},
		{"/list?from=25", 0, 9, "", "/list?from=10"},
		{"/list?from=-3", 0, 9, "", "/list?from=10"},
		{"/list?from=many", 0, 9, "", "/list?from=10"},
	} {
		got, at := turn(rows, 10, httptest.NewRequest("GET", c.address, nil))
		if got[0] != c.first || got[len(got)-1] != c.last || at.Previous != c.previous || at.Next != c.next || at.Start != c.first+1 || at.To != c.last+1 || at.Found != 25 {
			t.Errorf("%s: lines %d to %d, previous %q, next %q, and it says %d to %d of %d", c.address, got[0], got[len(got)-1], at.Previous, at.Next, at.Start, at.To, at.Found)
		}
	}
	// A second list on a page that already turns one has a place of its
	// own in the address, and leaves the other's where it is.
	got, at := turnBy(rows, 10, httptest.NewRequest("GET", "/list?covered=10&from=20", nil), "covered")
	if got[0] != 10 || got[9] != 19 || at.Previous != "/list?from=20" || at.Next != "/list?covered=20&from=20" {
		t.Errorf("a second list on the page: lines %d to %d, previous %q, next %q", got[0], got[9], at.Previous, at.Next)
	}
	if got, _ := turn(rows, 10, httptest.NewRequest("GET", "/list?covered=10&from=20", nil)); got[0] != 20 {
		t.Errorf("the first list took the second's place: it begins at line %d", got[0])
	}
	if got, at := turn(rows[:10], 10, httptest.NewRequest("GET", "/list", nil)); len(got) != 10 || at.Previous != "" || at.Next != "" {
		t.Errorf("a list that fits one page has pages to turn to: %+v", at)
	}
	if got, at := turn([]int(nil), 10, httptest.NewRequest("GET", "/list?from=3", nil)); len(got) != 0 || at.Previous != "" || at.Next != "" {
		t.Errorf("an empty list: %+v", at)
	}
}

// The Tags and Devices pages are read through a page at a time, and every
// line is on exactly one page.
func TestListPagesAreTurned(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	for i := 0; i < 620; i++ {
		if err := s.p.SaveTag("test", Tag{Name: fmt.Sprintf("site:city-%03d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < listMost+20; i++ {
		tok, _ := s.p.NewEnrollToken()
		if _, _, err := s.p.Enroll(tok, fmt.Sprintf("node-%04d", i)); err != nil {
			t.Fatal(err)
		}
	}
	admin := s.account("the-admin", "admin")
	_, first := admin.get("/tags?group=site")
	if !strings.Contains(first, "The first 300 of 620 are shown") || !strings.Contains(first, `<a class="chip" href="/tags?from=300&amp;group=site">Next 300</a>`) || strings.Contains(first, ">Previous 300<") {
		t.Error("the first page of 620 tags does not say so, or does not lead to the next and only the next")
	}
	_, second := admin.get("/tags?from=300&group=site")
	if !strings.Contains(second, "301 to 600 of 620 are shown") || !strings.Contains(second, `href="/tags?group=site">Previous 300</a>`) || !strings.Contains(second, `href="/tags?from=600&amp;group=site">Next 300</a>`) {
		t.Error("the second page of 620 tags does not say where it stands, or does not lead both ways")
	}
	_, third := admin.get("/tags?from=600&group=site")
	if !strings.Contains(third, "601 to 620 of 620 are shown") || strings.Contains(third, ">Next 300<") {
		t.Error("the last page of 620 tags does not say where it stands, or leads on")
	}
	seen := 0
	for i := 0; i < 620; i++ {
		name := fmt.Sprintf(">site:city-%03d</span>", i)
		if n := strings.Count(first, name) + strings.Count(second, name) + strings.Count(third, name); n == 1 {
			seen++
		}
	}
	if seen != 620 {
		t.Errorf("%d of 620 tags are on exactly one of the three pages", seen)
	}
	if _, page := admin.get("/tags?group=ring"); strings.Contains(page, `class="body turn"`) {
		t.Error("a list that fits one page has pages to turn to")
	}

	own := len(s.p.Devices()) - (listMost + 20)
	_, page := admin.get(fmt.Sprintf("/?from=%d", listMost))
	if n := strings.Count(page, `<td class="name"><a href="/devices/`); n != 20+own || !strings.Contains(page, fmt.Sprintf("%d to %d of %d are shown", listMost+1, listMost+20+own, listMost+20+own)) {
		t.Errorf("the second page of the Devices page shows %d devices", n)
	}
	if !strings.Contains(page, fmt.Sprintf(`href="/?from=%d&amp;tick=all">Tick all shown</a>`, listMost)) {
		t.Error("Tick all shown on the second page of devices leads back to the first")
	}
	if _, page := admin.get(fmt.Sprintf("/?from=%d&tick=all", listMost)); strings.Count(page, " checked>") != 20+own {
		t.Error("Tick all shown on the second page does not tick that page's devices")
	}
}
