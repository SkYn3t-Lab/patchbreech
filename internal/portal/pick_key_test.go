// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The form that makes an API key picks its devices and tags from long lists
// the way the job form does, and whatever it is shown again for, a search or
// a refusal, it still holds what was typed and chosen.
func TestTheKeyFormPicksFromLongListsAndForgetsNothing(t *testing.T) {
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
	vera := s.account("vera", "viewer")
	keys := func() int {
		s.p.mu.Lock()
		defer s.p.mu.Unlock()
		return len(s.p.accounts["vera"].Keys)
	}
	part := func(page, name string) string {
		m := regexp.MustCompile(`(?s)<div class="picker" data-kind="[a-z]*" data-name="` + name + `".*?</div>\s*<p class="hint">.*?</p>`).FindString(page)
		if m == "" {
			t.Fatalf("the page has no picker for %s", name)
		}
		return m
	}

	_, page := vera.get("/account")
	if devices := part(page, "device"); !strings.Contains(devices, "0 chosen of ") || !strings.Contains(page, `<script src="/static/picker.js" defer></script>`) {
		t.Error("the key form of an account with many devices has no devices picker, or does not load its script")
	}
	// A search: no key is made, and everything typed and chosen comes back.
	form := url.Values{"label": {"the rack dashboard"}, "about": {"reads rack 3"}, "ends": {"90"}, "where": {"chosen"}, "device": {ids["rack-03"]},
		"p_devices": {"read"}, "p_inventory": {"read"}, "find": {"device"}, "find_device": {"rack-4"}}
	status, back := vera.post("/account/keys", form)
	if status != 200 || keys() != 0 {
		t.Fatalf("a search in the key form: %d, and %d keys were made", status, keys())
	}
	devices := part(back, "device")
	if !strings.Contains(devices, "1 chosen of ") || !strings.Contains(devices, `value="`+ids["rack-03"]+`" checked> rack-03`) || strings.Count(devices, "> rack-4") != 10 {
		t.Errorf("the devices picker after a search: %s", text.Clip(devices, 700))
	}
	for what, want := range map[string]string{
		"the name":                  `name="label" type="text" maxlength="60" placeholder="the monitoring dashboard" value="the rack dashboard"`,
		"the description":           `value="reads rack 3"`,
		"when it ends":              `name="ends" value="90" checked`,
		"which devices":             `name="where" value="chosen" checked`,
		"a permission that was set": `<option value="read" selected>read</option>`,
	} {
		if !strings.Contains(back, want) {
			t.Errorf("shown again after a search, the form has lost %s", what)
		}
	}
	if strings.Count(back, `<option value="read" selected>read</option>`) != 2 || strings.Contains(back, `name="ends" value="30" checked`) {
		t.Error("shown again, the form ticks or selects something that was not chosen")
	}
	// A refusal keeps it all too: here, a key with no permission at all.
	refused := url.Values{"label": {"nothing allowed"}, "ends": {"7"}, "where": {"all"}, "found_device": {""}, "find_device": {""}}
	status, back = vera.post("/account/keys", refused)
	if status != 400 || keys() != 0 || !strings.Contains(back, `value="nothing allowed"`) || !strings.Contains(back, `name="ends" value="7" checked`) {
		t.Errorf("a refused key: %d, %d keys, and the form kept its name: %v", status, keys(), strings.Contains(back, `value="nothing allowed"`))
	}
	// With the box as it was shown, the form makes the key, for the devices chosen.
	form.Del("find")
	form.Set("found_device", "rack-4")
	form["device"] = []string{ids["rack-03"], ids["rack-41"]}
	if status, back := vera.post("/account/keys", form); status != 200 || keys() != 1 || !strings.Contains(back, "Your key is made.") {
		t.Fatalf("making the key after searching: %d, %d keys", status, keys())
	}
	s.p.mu.Lock()
	scope := s.p.accounts["vera"].Keys[0].Scope
	s.p.mu.Unlock()
	if scope.Devices != devicesChosen || len(scope.IDs) != 2 || scope.Grants[areaDevices] != levelRead || scope.Grants[areaInventory] != levelRead {
		t.Errorf("the key that was made: %+v", scope)
	}
}
