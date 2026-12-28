// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The Activity page is searched and read a page at a time, the pages follow
// one another without a gap or a line twice, and its spreadsheet holds every
// line the search leaves.
func TestTheActivityPageIsSearchedAndPaged(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.p.mu.Lock()
	for i := 0; i < 230; i++ {
		who := "robot"
		if i%10 == 0 {
			who = "Zelda"
		}
		s.p.note(who, fmt.Sprintf("Did thing number %03d", i))
	}
	s.p.note("robot", "=Began like a formula")
	s.p.mu.Unlock()
	v := s.account("vera", "viewer")
	things := regexp.MustCompile(`Did thing number (\d\d\d)`)
	older := regexp.MustCompile(`<a class="button" href="(/activity\?[^"]*before=\d+[^"]*)">Older</a>`)

	// Page after page, newest first, to the end.
	var seen []string
	at, pages := "/activity?q=thing+number", 0
	for at != "" {
		status, page := v.get(at)
		if status != 200 {
			t.Fatalf("%s: %d", at, status)
		}
		if found(t, page) != 230 {
			t.Fatalf("%s counts %d lines, want the 230 the search leaves on every page", at, found(t, page))
		}
		lines := things.FindAllStringSubmatch(page, -1)
		if len(lines) == 0 || len(lines) > activityPage {
			t.Fatalf("%s shows %d lines", at, len(lines))
		}
		for _, l := range lines {
			seen = append(seen, l[1])
		}
		at = ""
		if m := older.FindStringSubmatch(page); m != nil {
			at = strings.ReplaceAll(m[1], "&amp;", "&")
		}
		if pages++; pages > 5 {
			t.Fatal("the pages do not end")
		}
	}
	if pages != 3 || len(seen) != 230 {
		t.Fatalf("%d pages showed %d lines, want 3 and 230", pages, len(seen))
	}
	for i, n := range seen {
		if want := fmt.Sprintf("%03d", 229-i); n != want {
			t.Fatalf("line %d is number %s, want %s: a gap, a line twice or the wrong order", i, n, want)
		}
	}

	// By who, without regard to case, and by day.
	_, page := v.get("/activity?who=zelda")
	if found(t, page) != 23 || strings.Count(page, `<td class="meta">Zelda</td>`) != 23 || strings.Contains(page, `<td class="meta">robot</td>`) {
		t.Errorf("a search for who did it counts %d", found(t, page))
	}
	today, tomorrow := time.Now().Format("2006-01-02"), time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	if _, page := v.get("/activity?q=thing+number&since=" + today + "&until=" + today); found(t, page) != 230 {
		t.Errorf("today's lines, asked for by day: %d", found(t, page))
	}
	if _, page := v.get("/activity?since=" + tomorrow); found(t, page) != 0 || !strings.Contains(page, "Nothing matches") {
		t.Errorf("tomorrow's lines: %d", found(t, page))
	}
	if _, page := v.get("/activity?since=not-a-day&q=thing+number"); found(t, page) != 230 {
		t.Errorf("a day that is not one narrowed the page to %d", found(t, page))
	}
	// Text is looked for as it is: a percent sign is not a pattern.
	if _, page := v.get("/activity?q=%25"); found(t, page) != 0 {
		t.Errorf("a percent sign found %d lines", found(t, page))
	}

	// The spreadsheet holds every line the search leaves, not a page of them.
	heading, lines := sheetOf(t, v, "/activity.csv?q=thing+number")
	if len(lines) != 230 || strings.Join(heading, ",") != "when,who,what" || lines[0][2] != "Did thing number 229" || lines[229][2] != "Did thing number 000" {
		t.Errorf("the searched sheet has %d lines under %v", len(lines), heading)
	}
	if _, lines := sheetOf(t, v, "/activity.csv?who=zelda"); len(lines) != 23 {
		t.Errorf("the sheet of one person's lines has %d", len(lines))
	}
	if _, lines := sheetOf(t, v, "/activity.csv?q=began+like"); len(lines) != 1 || lines[0][2] != "'=Began like a formula" {
		t.Errorf("a line that begins like a formula: %v", lines)
	}
	_, searched := v.get("/activity?who=zelda")
	if !strings.Contains(searched, `href="/activity.csv?who=zelda">Download these 23 as a spreadsheet</a>`) {
		t.Error("the searched page does not lead to its own sheet")
	}

	// Who may not read the record gets neither.
	if err := s.p.SaveRole(builtIn, true, "keeper", "", map[string]string{areaInventory: levelRead}); err != nil {
		t.Fatal(err)
	}
	k := s.account("kim", "keeper")
	for _, path := range []string{"/activity", "/activity.csv"} {
		if status, body := k.get(path); status != 403 || strings.Contains(body, "thing number") {
			t.Errorf("an account without the activity record asked for %s: %d", path, status)
		}
	}
}
