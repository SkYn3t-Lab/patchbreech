// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"testing"
	"time"
)

// A store that fails again soon after it was read back is left alone for
// longer each time, to a minute, and the window in which a failure counts
// as the same trouble is longer than that.
func TestAStoreThatFailsAgainIsLeftAloneLonger(t *testing.T) {
	want := []time.Duration{0, 6 * time.Second, 12 * time.Second, 24 * time.Second, 48 * time.Second, time.Minute, time.Minute}
	for n, w := range want {
		if got := relapseWait(n); got != w {
			t.Errorf("after failure %d in a row: %v, want %v", n, got, w)
		}
	}
	if relapseWindow <= relapseWait(99) {
		t.Errorf("a failure after the longest wait, %v, would not count as the same trouble: the window is %v", relapseWait(99), relapseWindow)
	}
}
