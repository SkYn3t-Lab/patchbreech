// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// The Containers page says of one device what its reading said, and of
// several how many they are, with a count that leads to them: it never
// writes a line for each of however many devices there are.
func TestTheContainersPageCountsWhatReadingsSay(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	admin := s.account("the-admin", "admin")
	note := `{"containers":[],"note":"The running containers could not be listed: the engine did not answer."}`
	first := s.reportInside("quiet-01", note)
	_, page := admin.get("/containers")
	if !strings.Contains(page, `<p class="flash"><a href="/devices/`+first+`">quiet-01</a>: The running containers could not be listed`) || strings.Contains(page, `id="noted"`) {
		t.Error("with one device whose reading says something, the page does not say what it said")
	}
	ids := map[string]bool{first: true}
	for n := 2; n <= 40; n++ {
		ids[s.reportInside(fmt.Sprintf("quiet-%02d", n), note)] = true
	}
	s.reportInside("fine-01", `{"containers":[]}`)
	_, page = admin.get("/containers")
	if !strings.Contains(page, `<p class="flash" id="noted"><a href="/?of=container-notes">40 devices</a> say something about reading their containers`) {
		t.Error("with forty such devices the page does not count them and lead to them")
	}
	if n := strings.Count(page, `class="flash"`); n != 1 || strings.Contains(page, ">quiet-07</a>:") {
		t.Errorf("with forty such devices the page has %d notices, and names them", n)
	}
	set, words, ok := s.p.devicesOf("container-notes")
	if !ok || len(set) != 40 || words != "whose reading of their containers says something" {
		t.Errorf("the devices behind the count: %d, said as %q, known %v", len(set), words, ok)
	}
	for id := range set {
		if !ids[id] {
			t.Errorf("the device %s is behind the count and its reading said nothing", id)
		}
	}
	// Narrowed to one of them, the page says what that one said.
	if _, page := admin.get("/containers?device=" + first); !strings.Contains(page, `">quiet-01</a>: The running containers could not be listed`) || strings.Contains(page, `id="noted"`) {
		t.Error("narrowed to one device, the page does not say what its reading said")
	}
}
