// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The reason of a failed update is held by the update, not by the step.
func TestTheLogSaysWhyAnUpdateWasNotInstalled(t *testing.T) {
	out, errs := printedBoth(t, func() {
		logSteps(model.Task{ID: "r1", JobTitle: "Monthly"}, []model.StepResult{{Kind: "apply", Name: "Install updates", Status: "failed", Items: []model.ItemResult{
			{Provider: "vendor-release", Name: "Broken", From: "1.0", To: "2.0", Status: "failed", Detail: "the installer ended with status 7\nmore"},
			{Provider: "winget", Name: "Fine", Status: "installed"},
			{Provider: "winget", Name: "Waiting", Status: "left"},
		}}})
	})
	said := out + errs
	for _, want := range []string{"Step finished", "Update not installed", "Broken", "the installer ended with status 7"} {
		if !strings.Contains(said, want) {
			t.Errorf("the log does not say %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "Fine") || strings.Contains(said, "Waiting") || strings.Count(said, "Update not installed") != 1 {
		t.Errorf("the log speaks of updates that did not fail:\n%s", said)
	}
}
