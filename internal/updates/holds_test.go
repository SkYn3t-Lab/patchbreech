// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"strings"
	"testing"
)

// A job that asks for one update alone still says what is held, because
// what is left out is what an agent keeps from coming in with it.
func TestWhatIsHeldIsLeftOutOfAJobThatDoesNotNameIt(t *testing.T) {
	sel := model.Selection{Mode: "manual", Items: []model.Item{{Provider: "apt", Name: "curl"}}}.Holding([]model.Hold{{Pattern: "linux-*"}})
	chosen, _, skipped := sel.Pick([]model.Update{{Provider: "apt", Name: "linux-image-generic", Target: "2"}, {Provider: "apt", Name: "curl", Target: "2"}, {Provider: "apt", Name: "wget", Target: "2"}})
	if strings.Join(Names(chosen), " ") != "curl" || strings.Join(Names(skipped), " ") != "linux-image-generic" {
		t.Errorf("chosen %v, left out %v", Names(chosen), Names(skipped))
	}
}
