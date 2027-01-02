// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// With more devices and tags than a form can show, the job form has pickers:
// what is chosen, a box to search in, the first matches. They work with no
// script at all, by showing the form again, and nothing typed is lost.
func TestTheJobFormPicksFromLongListsWithoutAScript(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ids := map[string]string{}
	for i := 0; i < 70; i++ {
		tok, _ := s.p.NewEnrollToken()
		name := fmt.Sprintf("rack-%02d", i)
		id, _, err := s.p.Enroll(tok, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	for i := 0; i < 35; i++ {
		if err := s.p.SaveTag("administrator", Tag{Name: fmt.Sprintf("site-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	jobs := func() int {
		all, _, _, _, _ := s.p.snapshot()
		return len(all)
	}
	before := jobs()
	// part is the picker for one field, cut out of a page.
	part := func(page, name string) string {
		m := regexp.MustCompile(`(?s)<div class="picker" data-kind="[a-z]*" data-name="` + name + `".*?</div>\s*<p class="hint">.*?</p>`).FindString(page)
		if m == "" {
			t.Fatalf("the page has no picker for %s", name)
		}
		return m
	}
	ticked := func(part string) int { return strings.Count(part, " checked>") }

	_, form := admin.get("/jobs/new")
	devices := part(form, "device")
	if !strings.Contains(devices, "0 chosen of ") || ticked(devices) != 0 || strings.Count(devices, `type="checkbox" name="device"`) != pickMost || !strings.Contains(devices, "more match: type more of the name") {
		t.Errorf("the devices picker of a new form: %d ticked, %d offered", ticked(devices), strings.Count(devices, `type="checkbox" name="device"`))
	}
	if !strings.Contains(form, `<script src="/static/picker.js" defer></script>`) {
		t.Error("the form does not load the picker's script")
	}

	// A search, by its button: the form comes back, with the matches, what
	// was ticked still ticked and what was typed still there. Nothing is saved.
	asked := url.Values{"title": {"Patch the racks"}, "device": {ids["rack-03"]}, "tag": {"site-07"}, "find": {"device"}, "find_device": {"RACK-6"}, "mode": {"security"}, "when": {"now"}, "reboot": {"never"}}
	status, back := admin.post("/jobs", asked)
	devices = part(back, "device")
	if status != 200 || jobs() != before || !strings.Contains(back, `value="Patch the racks"`) {
		t.Fatalf("a search in the devices picker: %d, %d jobs where there were %d", status, jobs(), before)
	}
	if !strings.Contains(devices, "1 chosen of ") || ticked(devices) != 1 || !strings.Contains(devices, `value="`+ids["rack-03"]+`" checked> rack-03`) {
		t.Errorf("what was ticked before the search: %s", text.Clip(devices, 600))
	}
	if strings.Count(devices, "> rack-6") != 10 || strings.Contains(devices, "> rack-5") || !strings.Contains(devices, `name="find_device" value="RACK-6"`) || !strings.Contains(devices, `name="found_device" value="RACK-6"`) {
		t.Errorf("the matches for RACK-6: %s", text.Clip(devices, 900))
	}
	if tags := part(back, "tag"); ticked(tags) != 1 || !strings.Contains(tags, `value="site-07" checked> site-07`) {
		t.Errorf("a tag ticked before a search in another picker: %s", text.Clip(tags, 400))
	}

	// Enter in the box sends the form with no button named: the text in the
	// box is not what the matches were shown for, so it is a search too.
	asked.Del("find")
	asked.Set("found_device", "RACK-6")
	asked.Set("find_device", "rack-69")
	status, back = admin.post("/jobs", asked)
	if devices = part(back, "device"); status != 200 || jobs() != before || strings.Count(devices, "> rack-6") != 1 {
		t.Errorf("a search by Enter: %d, %d jobs: %s", status, jobs(), text.Clip(devices, 600))
	}
	// A search that finds nothing says so.
	asked.Set("find_device", "no-device-is-called-this")
	if _, back = admin.post("/jobs", asked); !strings.Contains(part(back, "device"), "Nothing else matches.") {
		t.Error("a search that finds nothing does not say so")
	}

	// With the box as it was shown, the form is the form: it is saved, with
	// what was chosen across the searches.
	asked.Set("find_device", "rack-69")
	asked.Set("found_device", "rack-69")
	asked["device"] = []string{ids["rack-03"], ids["rack-69"]}
	asked["xtag"] = []string{"site-09"}
	if status, back := admin.post("/jobs", asked); status != 303 || jobs() != before+1 {
		t.Fatalf("saving the form after searching: %d %s", status, text.Clip(back, 300))
	}
	all, _, _, _, _ := s.p.snapshot()
	for _, j := range all {
		if j.Title != "Patch the racks" {
			continue
		}
		if len(j.Devices) != 2 || len(j.Tags) != 1 || j.Tags[0] != "site-07" || len(j.ExcludeTags) != 1 || j.ExcludeTags[0] != "site-09" {
			t.Errorf("the job that was saved: devices %v, tags %v, without %v", j.Devices, j.Tags, j.ExcludeTags)
		}
	}

	// What the script asks: matches a page at a time, and how many.
	var answer struct {
		Items []pick `json:"items"`
		Next  string `json:"next"`
		Total int    `json:"total"`
	}
	ask := func(v *visitor, path string) int {
		status, body := v.get(path)
		answer.Items, answer.Next, answer.Total = nil, "", 0
		if status == 200 {
			if err := json.Unmarshal([]byte(body), &answer); err != nil {
				t.Fatalf("%s: %v\n%s", path, err, body)
			}
		}
		return status
	}
	if status := ask(admin, "/pick/devices?q=RACK-"); status != 200 || answer.Total != 70 || len(answer.Items) != pickMost || answer.Next != "50" || answer.Items[0].Label != "rack-00" || answer.Items[0].ID != ids["rack-00"] {
		t.Errorf("the first matches for rack-: %d, %d of %d, next %q", status, len(answer.Items), answer.Total, answer.Next)
	}
	if status := ask(admin, "/pick/devices?q=RACK-&after=50"); status != 200 || len(answer.Items) != 20 || answer.Next != "" || answer.Items[19].Label != "rack-69" {
		t.Errorf("the rest of them: %d, %d, next %q", status, len(answer.Items), answer.Next)
	}
	if status := ask(admin, "/pick/tags?q=site-1"); status != 200 || answer.Total != 10 || answer.Items[0].ID != "site-10" {
		t.Errorf("tags by a piece of a name: %d, %d", status, answer.Total)
	}
	if status := ask(admin, "/pick/devices?q=no-device-is-called-this"); status != 200 || answer.Total != 0 || answer.Items == nil {
		t.Errorf("a name no device has: %d %+v", status, answer)
	}
	// A viewer reads the devices and so may ask; a role that reads only the
	// inventory may not, and learns no name.
	if status := ask(s.account("vera", "viewer"), "/pick/devices?q=rack-0"); status != 200 || answer.Total != 10 {
		t.Errorf("a viewer asks for devices: %d", status)
	}
	if err := s.p.SaveRole(builtIn, true, "keeper", "", map[string]string{areaInventory: levelRead}); err != nil {
		t.Fatal(err)
	}
	keeper := s.account("kim", "keeper")
	for _, path := range []string{"/pick/devices?q=rack", "/pick/tags?q=site"} {
		if status, body := keeper.get(path); status != 403 || strings.Contains(body, "rack-0") || strings.Contains(body, "site-0") {
			t.Errorf("a role without the devices, the tags, jobs or keys asked %s: %d", path, status)
		}
	}
}

// TestAPersonsOwnTagsComeFirst: there is a tag by rule for every kind of
// update, and nobody should have to search for the tag they made.
func TestAPersonsOwnTagsComeFirst(t *testing.T) {
	got := tagPicks([]Tag{{Name: "apt", Dynamic: true}, {Name: "web"}, {Name: "Edge"}, {Name: "zypper", Dynamic: true}})
	var names []string
	for _, c := range got {
		names = append(names, c.ID)
	}
	if strings.Join(names, " ") != "Edge web apt zypper" {
		t.Error(names)
	}
}

// With few devices and tags the form is the form it is with many: the
// same box to search in and the same list of matches, so that a small
// fleet is worked with the way a large one is.
func TestAShortListIsChosenFromLikeALongOne(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	_, form := admin.get("/jobs/new")
	if !strings.Contains(form, `class="picker" data-kind="devices"`) || !strings.Contains(form, `name="find_device"`) || !strings.Contains(form, "0 chosen of 2") ||
		strings.Count(form, `<input type="checkbox" name="device" value="`) != 2 {
		t.Error("a form with a handful of devices does not offer them in the picker a large fleet has")
	}
}

// A job or policy that was for a kind there is no longer shows it, ticked:
// saved again without it, it would be for every kind.
func TestAFormKeepsAKindThatIsNoLongerThere(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.signIn(url.Values{"with": {"token"}, "token": {s.adminToken}})
	asked := url.Values{"title": {"Inside"}, "provider": {"container-packages", "apt"}, "find": {"device"}, "mode": {"all"}, "when": {"now"}, "reboot": {"never"}}
	_, form := admin.post("/jobs", asked)
	if n := strings.Count(form, `name="provider" value="container-packages" checked> container-packages (this kind is no longer there)`); n != 1 {
		t.Errorf("the kind that is gone is there %d times", n)
	}
	if strings.Count(form, `name="provider" value="apt" checked`) != 1 || strings.Count(form, "no longer there") != 1 {
		t.Error("the other kinds are not as they were ticked")
	}
}
