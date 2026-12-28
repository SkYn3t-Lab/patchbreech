// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A device has the highest importance and the shortest deadlines of its
// tags, and the portal's own deadlines where no tag has one.
func TestWhatADevicesTagsAskOfIt(t *testing.T) {
	s := newSite(t)
	s.set("due_critical_days", "14")
	s.set("due_high_days", "30")
	for _, one := range []Tag{{Name: "servers"}, {Name: "shop"}, {Name: "plain"}} {
		if err := s.p.SaveTag(builtIn, one); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.PlanTag(builtIn, "servers", "low", Deadlines{Critical: 10}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.PlanTag(builtIn, "shop", "high", Deadlines{Critical: 21, Exploited: 3}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		tags       []string
		importance string
		days       Deadlines
	}{
		{nil, "moderate", Deadlines{Critical: 14, High: 30}},
		{[]string{"plain", "gone"}, "moderate", Deadlines{Critical: 14, High: 30}},
		{[]string{"servers"}, "low", Deadlines{Critical: 10, High: 30}},
		{[]string{"shop"}, "high", Deadlines{Exploited: 3, Critical: 21, High: 30}},
		{[]string{"servers", "shop"}, "high", Deadlines{Exploited: 3, Critical: 10, High: 30}},
	} {
		s.p.mu.Lock()
		got := s.p.careOf("x", c.tags)
		s.p.done()
		if got.Importance != c.importance || got.Deadlines != c.days {
			t.Errorf("%v: %+v, want %s and %+v", c.tags, got, c.importance, c.days)
		}
	}
	if err := s.p.PlanTag(builtIn, "shop", "vital", Deadlines{}); err == nil {
		t.Error("an importance nobody knows was kept")
	}
	if err := s.p.PlanTag(builtIn, "shop", "high", Deadlines{Low: -1}); err == nil {
		t.Error("a deadline before today was kept")
	}
}

// The page, its spreadsheet and the API say the same.
func TestPatchingTimes(t *testing.T) {
	s := newSite(t)
	admin := s.account("ada", "admin")
	if _, page := admin.get("/patching-times"); !strings.Contains(page, `id="nodeadline"`) || !strings.Contains(page, ">none</span>") {
		t.Error("with no deadline and nothing counted the page does not say so")
	}
	s.set("due_critical_days", "14")
	s.p.store.(*fileStore).fixes = []fixCell{
		{Importance: "high", Urgency: "critical", Fixed: 3, Mean: 5.3, Median: 4, Due: 4, InTime: 3, Open: 2, Late: 1, Held: 1},
		{Importance: "moderate", Urgency: "exploited", Open: 1},
	}
	code, page := admin.get("/patching-times?days=30")
	for _, want := range []string{`<strong>75.0 %</strong> by the deadline`, "3 fixed; mean 5.3 days, median 4.0 days", "1 late", "1 fix is past the deadline now, 1 of them held on purpose", "within 14 days"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page (%d) does not say %q", code, want)
		}
	}
	if strings.Contains(page, `id="nodeadline"`) {
		t.Error("the page says there is no deadline")
	}
	if _, sheet := admin.get("/patching-times.csv"); !strings.Contains(sheet, "critical,high,3,75.0,5.3,4.0,2,1,1") || !strings.Contains(sheet, "exploited,moderate,0,,0.0,0.0,1,0,0") {
		t.Errorf("the spreadsheet: %s", sheet)
	}
	ask := s.asker(s.key("ada", KeyScope{Grants: map[string]string{areaOverview: levelRead, areaTags: levelWrite}, Devices: devicesAll}))
	var times struct {
		Days  int
		Cells []struct {
			Urgency string
			Share   *float64 `json:"by_deadline_percent"`
			Late    int
		}
	}
	if code, body := ask("GET", "/api/v2/patching-times", "", &times); code != 200 || times.Days != 90 || len(times.Cells) != 2 || times.Cells[0].Urgency != "exploited" || times.Cells[0].Share != nil || *times.Cells[1].Share != 75 || times.Cells[1].Late != 1 {
		t.Errorf("the API: %d %s", code, body)
	}
	for _, bad := range []string{"?days=0", "?days=1000", "?days=ten", "?tag=nobody"} {
		if code, _ := ask("GET", "/api/v2/patching-times"+bad, "", nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	// A tag's plan, on the page and by a key; what is not sent stays.
	if err := s.p.SaveTag(builtIn, Tag{Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	if code, _ := admin.post("/tags/shop/plan", url.Values{"importance": {"high"}, "days_critical": {"7"}, "days_low": {""}}); code != http.StatusSeeOther {
		t.Errorf("the plan of a tag: %d", code)
	}
	if _, page := admin.get("/tags"); !strings.Contains(page, "high importance, critical within 7 days") {
		t.Error("the Tags page does not say the plan")
	}
	var tag apiTag
	if code, body := ask("PUT", "/api/v2/tags/shop", `{"days_high": 20}`, &tag); code != 200 || tag.Importance != "high" || tag.DaysCritical != 7 || tag.DaysHigh != 20 {
		t.Errorf("a plan by a key: %d %s", code, body)
	}
	if code, _ := ask("PUT", "/api/v2/tags/nobody", `{"days_high": 20}`, nil); code != http.StatusNotFound {
		t.Errorf("the plan of no tag: %d", code)
	}
}

// A hold says when to look at it again, and the Dashboard says when that day
// has come. Nothing is let go by itself.
func TestAHoldIsLookedAtAgain(t *testing.T) {
	s := newSite(t)
	admin := s.account("ada", "admin")
	if code, _ := admin.post("/settings/held", url.Values{"pattern": {"openssl*"}, "why": {"breaks the till"}, "review": {"someday"}}); code != http.StatusBadRequest {
		t.Errorf("a day that is none: %d", code)
	}
	if code, _ := admin.post("/settings/held", url.Values{"pattern": {"openssl*"}, "why": {"breaks the till"}, "review": {"2099-01-31"}}); code != http.StatusSeeOther {
		t.Fatalf("a hold with a day: %d", code)
	}
	if _, page := admin.get("/held"); !strings.Contains(page, "look again on 31 Jan 2099") {
		t.Error("the Held page does not say the day")
	}
	if _, page := admin.get("/dashboard"); strings.Contains(page, "to be looked at again") {
		t.Error("the Dashboard asks for it before its day")
	}
	id := s.p.Holds[0].ID
	yesterday := time.Now().Add(-24 * time.Hour).Format("2006-01-02")
	if code, _ := admin.post("/settings/held/"+id+"/change", url.Values{"why": {"the till is replaced in May"}, "review": {yesterday}}); code != http.StatusSeeOther {
		t.Fatalf("changing it: %d", code)
	}
	if h := s.p.Holds[0]; h.Why != "the till is replaced in May" || h.Says("openssl", "9") == "" || !strings.HasPrefix(h.Says("openssl", "9"), model.HeldMark) {
		t.Errorf("after the change: %+v", h)
	}
	if _, page := admin.get("/dashboard"); !strings.Contains(page, "to be looked at again") {
		t.Error("the Dashboard does not ask for it on its day")
	}
	ask := s.asker(s.key("ada", KeyScope{Grants: map[string]string{areaSettings: levelWrite}, Devices: devicesAll}))
	var hold apiHold
	if code, body := ask("PUT", "/api/v2/held/"+id, `{"review": ""}`, &hold); code != 200 || hold.Review != "" || hold.Why != "the till is replaced in May" {
		t.Errorf("by a key, without a day: %d %s", code, body)
	}
}
