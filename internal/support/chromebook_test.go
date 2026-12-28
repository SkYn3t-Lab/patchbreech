// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package support

import (
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

func TestChromebookEnd(t *testing.T) {
	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for system, want := range map[string]string{
		"ChromeOS 150, updates from Google until 2030-06-01": Supported,
		"ChromeOS 90, updates from Google until 2025-06-01":  Ended,
		"ChromeOS 150": Unknown,
	} {
		if got := Judge(&model.Asset{SystemID: "chromeos", System: system}, today, 90); string(got.State) != string(want) {
			t.Errorf("%s: %s, want %s (%s)", system, got.State, want, got.Text)
		}
	}
}
