// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Of updates that are equally serious the likeliest to be attacked is listed
// and installed first, and the command says the score.
func TestTheLikeliestUpdateIsFirst(t *testing.T) {
	some := []model.Update{
		{Provider: "winget", Name: "plain", Target: "2"},
		{Provider: "winget", Name: "quiet", Target: "2", Security: true, CVEs: []string{"CVE-2032-0001"}, Likelihood: 0.002},
		{Provider: "winget", Name: "likely", Target: "2", Security: true, CVEs: []string{"CVE-2032-0002"}, Likelihood: 0.876},
		{Provider: "winget", Name: "worst", Target: "2", Security: true, Severity: "critical"},
	}
	want := []string{"worst", "likely", "quiet", "plain"}
	h := &Home{report: &model.Report{Updates: some}}
	waiting := h.waiting()
	var listed, installed []string
	for _, w := range waiting {
		listed = append(listed, w.Name)
	}
	for _, batch := range batches(some) {
		for _, u := range batch {
			installed = append(installed, u.Name)
		}
	}
	if !slices.Equal(listed, want) || !slices.Equal(installed, want) {
		t.Errorf("listed %v and installed %v, want %v", listed, installed, want)
	}
	lines := strings.Split(strings.TrimSpace(updateWords(waiting)), "\n")
	if len(lines) != 4 || strings.Contains(lines[0], "EPSS") || !strings.HasSuffix(lines[1], "\tsecurity\tEPSS 88%") || !strings.HasSuffix(lines[2], "\tEPSS under 1%") {
		t.Errorf("the command prints %q", lines)
	}
}
