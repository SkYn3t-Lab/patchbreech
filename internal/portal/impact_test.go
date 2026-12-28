// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestStepsCarryTheNarrowingInTheMode(t *testing.T) {
	j := &Job{Select: model.Selection{Mode: "security", Only: "routine"}}
	found := false
	for _, s := range j.steps(nil) {
		if s.Kind == "apply" {
			found = true
			if s.Select.Mode != "security+routine" || s.Select.Only != "" {
				t.Errorf("the step's selection is %+v", *s.Select)
			}
		}
	}
	if !found {
		t.Error("no install step")
	}
	if j.Select.Mode != "security" || j.Select.Only != "routine" {
		t.Errorf("the job itself was changed: %+v", j.Select)
	}
}

func TestTagRuleByImpact(t *testing.T) {
	d := &Device{Report: &model.Report{Updates: []model.Update{
		{Provider: "apt", Name: "curl", Current: "8.5.0-1", Target: "8.5.0-2"},
		{Provider: "apt", Name: "linux-image-generic", Current: "6.8.0-60", Target: "6.8.0-61"},
		{Provider: "apt", Name: "openssh-server", Current: "1:9.6p1-1", Blocked: "kept back"},
	}}}
	for class, want := range map[string]bool{model.ImpactRoutine: true, model.ImpactRestart: true, model.ImpactHands: false, model.ImpactRestartHands: false} {
		if got := (Rule{Impact: class}).matches(d); got != want {
			t.Errorf("a device with a routine and a restart update pending matches %q: %v, want %v", class, got, want)
		}
	}
	if (Rule{Impact: model.ImpactRoutine}).matches(&Device{}) {
		t.Error("a device that has never reported matches")
	}
}
