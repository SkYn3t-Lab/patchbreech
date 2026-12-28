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

// A device's own tags are chosen from a list that may be long: its page
// shows the ones it has and searches the rest, a search saves nothing, and
// only the tags a person puts on a device are offered.
func TestADevicesTagsArePickedFromALongList(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, _, err := s.p.Enroll(tok, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		if err := s.p.SaveTag("test", Tag{Name: fmt.Sprintf("site-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.p.SaveTag("test", Tag{Name: "site-linux", Dynamic: true, Rule: Rule{OS: "linux"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.p.SetDeviceTags("test", id, []string{"site-07"}); err != nil {
		t.Fatal(err)
	}
	has := func() string {
		for _, d := range s.p.Devices() {
			if d.ID == id {
				return strings.Join(d.ManualTags, " ")
			}
		}
		return "no such device"
	}
	admin := s.account("the-admin", "admin")
	part := func(page string) string {
		m := regexp.MustCompile(`(?s)<div class="picker" data-kind="manual-tags" data-name="tag".*?</div>\s*<p class="hint">.*?</p>`).FindString(page)
		if m == "" {
			t.Fatal("the device's page has no picker for its tags")
		}
		return m
	}
	// send posts the tags form and says where the portal sends the
	// browser, without the place on the page.
	send := func(form url.Values) (int, string) {
		form.Set("csrf", admin.csrf)
		resp, err := admin.client.PostForm(admin.base+"/devices/"+id+"/tags", form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		to, _, _ := strings.Cut(resp.Header.Get("Location"), "#")
		return resp.StatusCode, to
	}
	// A new site has one manual tag of its own.
	_, page := admin.get("/devices/" + id)
	if p := part(page); !strings.Contains(p, "1 chosen of 61") || !strings.Contains(p, `value="site-07" checked> site-07`) || !strings.Contains(page, `<script src="/static/picker.js" defer></script>`) {
		t.Errorf("the picker of a device with one of 61 tags: %s", text.Clip(part(page), 500))
	}
	// A search, with another tag ticked: nothing is saved, and both the
	// tick and the matches come back.
	status, to := send(url.Values{"tag": {"site-07", "site-21"}, "find": {"tag"}, "find_tag": {"SITE-3"}})
	if status != 303 || !strings.HasPrefix(to, "/devices/"+id+"?") || has() != "site-07" {
		t.Fatalf("a search in a device's tags: %d to %s, and the device now has %q", status, to, has())
	}
	_, back := admin.get(to)
	p := part(back)
	if !strings.Contains(p, "2 chosen of 61") || !strings.Contains(p, `value="site-21" checked`) || strings.Count(p, "> site-3") != 10 || strings.Contains(p, "site-linux") {
		t.Errorf("the picker after a search: %s", text.Clip(p, 900))
	}
	// Enter in the box is a search too: the text is not what the matches
	// were shown for.
	if _, to := send(url.Values{"tag": {"site-21"}, "found_tag": {"site-3"}, "find_tag": {"site-4"}}); !strings.Contains(to, "find_tag=site-4") || has() != "site-07" {
		t.Errorf("Enter in the search box saved the tags or lost the search: sent to %s, and the device has %q", to, has())
	}
	// Saved with the box as it was shown.
	if status, to := send(url.Values{"tag": {"site-21", "site-33"}, "found_tag": {"site-3"}, "find_tag": {"site-3"}}); status != 303 || to != "/devices/"+id || has() != "site-21 site-33" {
		t.Errorf("saving a device's tags after a search: %d to %s, and the device has %q", status, to, has())
	}
	// The script's list is the manual tags alone.
	var answer struct {
		Items []pick
		Total int
	}
	_, body := admin.get("/pick/manual-tags?q=site-")
	if err := json.Unmarshal([]byte(body), &answer); err != nil || answer.Total != 60 {
		t.Errorf("the list of manual tags: %d of them, %v", answer.Total, err)
	}
	if status, _ := s.account("nobody-much", "viewer").post("/devices/"+id+"/tags", url.Values{"tag": {"site-01"}, "find": {"tag"}}); status != 403 {
		t.Errorf("a role that may not tag searched a device's tags: %d", status)
	}
}
