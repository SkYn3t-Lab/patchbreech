// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"strings"
	"testing"
)

func TestACheckAndItsRepair(t *testing.T) {
	for _, c := range []struct {
		name, repair string
		ends         []int // of each script, in the order they run
		status       string
		says         string
	}{
		{"it holds", "fix", []int{0}, "ok", "said 0"},
		{"no repair", "", []int{3}, "failed", "said 0"},
		{"repaired", "fix", []int{3, 0, 0}, "ok", model.CheckRepairedWords},
		{"the repair fails and it holds", "fix", []int{3, 1, 0}, "ok", model.CheckRepairedWords},
		{"the repair does not help", "fix", []int{3, 0, 4}, "failed", "did not change that"},
	} {
		var ran []string
		status, _, out := runPackageCheckStep(context.Background(), model.Step{Kind: "check", Body: "look", Repair: c.repair}, func(_ context.Context, _, body string) (int, string) {
			n := len(ran)
			ran = append(ran, body)
			return c.ends[n], "said " + string(rune('0'+n))
		})
		if status != c.status || !strings.HasPrefix(out, c.says) && !strings.Contains(out, c.says) || len(ran) != len(c.ends) {
			t.Errorf("%s: %s, %q after %v", c.name, status, out, ran)
		}
	}
}
