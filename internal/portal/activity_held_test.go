// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// awayForReading is a store whose activity record cannot be read, as a
// database that is away cannot be.
type awayForReading struct{ store }

func (awayForReading) activity(activityAsk) ([]activityLine, int, error) {
	return nil, 0, errors.New("the database is away")
}

// While the database cannot be read, the activity record is still served:
// from the lines the portal holds in memory, searched as asked, and the
// page says that this is what it shows.
func TestTheActivityRecordIsServedFromMemoryWhileTheDatabaseIsAway(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.p.mu.Lock()
	for i := 0; i < 40; i++ {
		who := "robot"
		if i%4 == 0 {
			who = "zelda"
		}
		s.p.note(who, fmt.Sprintf("Did thing number %03d", i))
	}
	s.p.mu.Unlock()
	v := s.account("vera", "viewer")
	s.p.mu.Lock()
	s.p.store = awayForReading{s.p.store}
	s.p.mu.Unlock()

	status, page := v.get("/activity?q=thing+number")
	if status != 200 || found(t, page) != 40 || !strings.Contains(page, "cannot reach its database just now, so these are the lines it holds in memory") {
		t.Fatalf("the page while the database is away: %d, counting %d", status, found(t, page))
	}
	if !strings.Contains(page, "Did thing number 039") || strings.Index(page, "number 039") > strings.Index(page, "number 038") || strings.Contains(page, ">Older</a>") {
		t.Error("the lines held in memory are not shown newest first, or an older page is offered that cannot be had")
	}
	if _, page := v.get("/activity?who=ZELDA"); found(t, page) != 10 || strings.Contains(page, `<td class="meta">robot</td>`) {
		t.Errorf("a search of the lines held in memory counts %d", found(t, page))
	}
	if _, lines := sheetOf(t, v, "/activity.csv?who=zelda"); len(lines) != 10 {
		t.Errorf("the spreadsheet while the database is away has %d lines", len(lines))
	}
	// The API answers its first page the same way.
	key, err := s.p.NewAPIKey("vera", "reader", "", KeyScope{Grants: map[string]string{areaActivity: levelRead}, Devices: devicesAll})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", s.srv.URL+"/api/v2/activity?q=thing+number&limit=5", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.Count(string(body), `"what"`) != 5 || resp.Header.Get("X-Total-Count") != "40" || !strings.Contains(string(body), "Did thing number 039") {
		t.Errorf("the API while the database is away: %d, a total of %q: %s", resp.StatusCode, resp.Header.Get("X-Total-Count"), text.Clip(string(body), 300))
	}
}
