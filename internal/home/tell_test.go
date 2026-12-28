// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"net/http"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

func TestWhatANotificationSays(t *testing.T) {
	update := func(security bool, way string) Waiting {
		return Waiting{Key: "k", To: "2", Security: security, Way: way}
	}
	working := &Work{Keys: []string{"a", "b"}, State: map[string]string{"a": "installing", "b": "pending"}}
	ended := func(a, b string) *Work {
		return &Work{Keys: []string{"a", "b"}, State: map[string]string{"a": a, "b": b}, Done: true}
	}
	off, safe := Schedule{Mode: "off"}, Schedule{Mode: "safe"}
	fine, gone := &support.Verdict{State: support.Supported}, &support.Verdict{State: support.Ended, Text: "Support for it ended."}
	for _, c := range []struct {
		name        string
		before, now *State
		title       string
		words       string
	}{
		{"the first look", nil, &State{Restart: true}, "", ""},
		{"a service that does not answer", &State{}, nil, "", ""},
		{"nothing new", &State{Work: working}, &State{Work: working}, "", ""},
		{"a failure", &State{Work: working}, &State{Work: ended("installed", "failed"), Restart: true}, "Updates could not be installed", "1 update was not installed. Open patchbreech for what the installer said."},
		{"a failure with all asked for", &State{Work: working}, &State{Work: ended("failed", "failed"), Tell: "all"}, "Updates could not be installed", "2 updates were not installed. Open patchbreech for what the installer said."},
		{"a restart", &State{Work: working}, &State{Work: ended("installed", "installed"), Restart: true}, "Restart required", "Restart this computer to finish installing updates."},
		{"an end nobody has to act on", &State{Work: working}, &State{Work: ended("installed", "installed")}, "", ""},
		{"an end with all asked for", &State{Work: working}, &State{Work: ended("installed", "installed"), Tell: "all"}, "Updates installed", "2 updates were installed."},
		{"an end that was told of", &State{Work: ended("installed", "installed"), Tell: "all"}, &State{Work: ended("installed", "installed"), Tell: "all"}, "", ""},
		{"updates the schedule installs", &State{}, &State{Updates: []Waiting{update(true, "")}}, "", ""},
		{"a manual update", &State{}, &State{Updates: []Waiting{update(false, "manual")}}, "Updates are waiting for you", "1 update is not installed automatically. Open patchbreech to choose."},
		{"automatic updates turned off by somebody who saw them", &State{Updates: []Waiting{update(true, "")}}, &State{Schedule: off, Updates: []Waiting{update(true, "")}}, "", ""},
		{"updates with automatic updates off", &State{Schedule: off}, &State{Schedule: off, Updates: []Waiting{update(true, ""), update(false, "")}}, "Updates are waiting for you", "2 updates are not installed automatically. Open patchbreech to choose."},
		{"security updates alone are installed", &State{Schedule: safe}, &State{Schedule: safe, Updates: []Waiting{update(true, ""), update(false, "")}}, "Updates are waiting for you", "1 update is not installed automatically. Open patchbreech to choose."},
		{"an excluded update", &State{Schedule: off}, &State{Schedule: off, Updates: []Waiting{update(false, "excluded")}}, "", ""},
		{"no more than before", &State{Schedule: off, Updates: []Waiting{update(false, "")}}, &State{Schedule: off, Updates: []Waiting{update(false, "")}}, "", ""},
		{"support that ended", &State{Support: fine}, &State{Support: gone}, "This system is out of support", "Support for it ended."},
		{"support that had ended", &State{Support: gone}, &State{Support: gone}, "", ""},
		{"support read for the first time", &State{}, &State{Support: gone}, "", ""},
		{"off", &State{Work: working}, &State{Work: ended("failed", "failed"), Restart: true, Tell: "off"}, "", ""},
	} {
		if title, words := News(c.before, c.now); title != c.title || words != c.words {
			t.Errorf("%s: %q %q", c.name, title, words)
		}
	}
}

func TestThePageKeepsWhenToNotify(t *testing.T) {
	p, h, _, _ := opened(t)
	in := letIn(t, p)
	kept := func() string {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.kept.Tell
	}
	if w := ask(p, "POST", at+"/api/tell", `{"tell":"all"}`, "Origin", at); w.Code != http.StatusForbidden {
		t.Errorf("without being let in: %d", w.Code)
	}
	if w := ask(p, "POST", at+"/api/tell", `{"tell":"all"}`, "Origin", at, "Cookie", in); w.Code != http.StatusOK || kept() != "all" {
		t.Errorf("every installation: %d, kept %q", w.Code, kept())
	}
	if w := ask(p, "POST", at+"/api/tell", `{"tell":"loudly"}`, "Origin", at, "Cookie", in); w.Code != http.StatusConflict || kept() != "all" {
		t.Errorf("a way there is none of: %d, kept %q", w.Code, kept())
	}
	if w := ask(p, "POST", at+"/api/tell", `{"tell":"off"}`, "Origin", at, "Cookie", in); w.Code != http.StatusOK || kept() != "off" {
		t.Errorf("off: %d, kept %q", w.Code, kept())
	}
}
