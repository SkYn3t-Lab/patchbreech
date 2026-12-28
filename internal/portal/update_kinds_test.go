// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/url"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Every kind the agent knows is in the forms, so that a job or a policy can
// name it, and the firmware is set apart from what "everything" takes along.
func TestEveryKindOfUpdateCanBeNamed(t *testing.T) {
	listed := map[string]bool{}
	for _, k := range updates.UpdateKinds {
		if listed[k.Kind] || k.Words == "" {
			t.Errorf("%s is listed twice, or without words", k.Kind)
		}
		listed[k.Kind] = true
	}
	known := map[string]bool{}
	for _, p := range updates.Providers("", updates.Options{}, "") {
		known[p.Name()] = true
		if !listed[p.Name()] {
			t.Errorf("the forms do not have the kind %s", p.Name())
		}
	}
	for kind := range listed {
		if !known[kind] {
			t.Errorf("the forms have the kind %s, which the agent does not know", kind)
		}
	}

	s := newSite(t)
	admin := s.account("the-admin", "admin")
	_, form := admin.get("/jobs/new")
	apart := strings.Index(form, "Only when ticked")
	if apart < 0 {
		t.Fatal("the form does not set apart what has to be ticked")
	}
	for kind := range known {
		at := strings.Index(form, `name="provider" value="`+kind+`"`)
		switch {
		case updates.ReportOnlyKinds[kind]:
			if at >= 0 {
				t.Errorf("a job can be told to install %s, which is only reported", kind)
			}
		case at < 0:
			t.Errorf("a job cannot name %s", kind)
		case model.OnlyWhenNamed[kind] != (at > apart):
			t.Errorf("%s stands on the wrong side of what has to be ticked", kind)
		}
	}
	if strings.Contains(form, `name="provider" value="apt" checked`) {
		t.Error("a new job has a kind ticked already")
	}
	_, tags := admin.get("/tags")
	for kind := range known {
		if !strings.Contains(tags, `<option value="`+kind+`">`) {
			t.Errorf("a tag cannot be made for %s", kind)
		}
	}

	// A form that was refused keeps what was ticked.
	_, again := admin.post("/jobs", url.Values{"title": {""}, "mode": {"all"}, "provider": {model.DellKind, "apt"}, "when": {"now"}, "reboot": {"never"}})
	for _, kind := range []string{model.DellKind, "apt"} {
		if !strings.Contains(again, `name="provider" value="`+kind+`" checked`) {
			t.Errorf("the refused form lost the tick of %s", kind)
		}
	}
	if strings.Contains(again, `value="winget" checked`) {
		t.Error("the refused form has a tick nobody made")
	}
}
