// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// logSteps writes down how each step of a job ended, and why each update that
// was not installed was not, so that the machine's own log says it when the
// portal cannot be asked.
func logSteps(t model.Task, results []model.StepResult) {
	for _, s := range results {
		level := "info"
		if s.Status != "ok" && s.Status != "skipped" {
			level = "warn"
		}
		logs.Logf(level, "Step finished", "job", t.JobTitle, "job_id", t.JobID, "run", t.ID, "device", t.Target, "step", s.Kind+" "+s.Name, "status", s.Status, "exit", s.Exit, "output", text.FirstLine(strings.TrimSpace(s.Output)))
		for _, i := range s.Items {
			if i.Status == "installed" || i.Status == "removed" || i.Status == "left" {
				continue
			}
			logs.Logf("warn", map[bool]string{true: "Software not changed", false: "Update not installed"}[model.Changes(s.Kind)], "job", t.JobTitle, "run", t.ID, "device", t.Target, "provider", i.Provider, "update", i.Name, "from", i.From, "to", i.To, "status", i.Status, "reason", text.ClipWords(text.FirstLine(strings.TrimSpace(i.Detail)), 500))
		}
	}
}
