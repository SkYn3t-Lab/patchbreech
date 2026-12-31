// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestAMachineWithNothingToAskIsNotCalledUpToDate(t *testing.T) {
	for _, c := range []struct {
		what   string
		report model.Report
		said   bool
	}{
		{"no kind of update was found", model.Report{Errors: map[string]string{}}, true},
		{"one was, with nothing pending", model.Report{Providers: []string{"apt"}, Errors: map[string]string{}}, false},
		{"the machine could not be reached", model.Report{Errors: map[string]string{"connection": "refused"}}, false},
	} {
		sayNothingAsked(&c.report)
		if got := c.report.Errors["updates"] == nothingAsked; got != c.said {
			t.Errorf("%s: said is %v, want %v", c.what, got, c.said)
		}
	}
}
