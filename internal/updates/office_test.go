// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import "testing"

// The rows are in the form of Microsoft's update history page.
func TestOfficeAnswers(t *testing.T) {
	page := "## Supported Versions\n\n| **Channel** | **Version** | **Build** |\n| --- | --- | --- |\n" +
		"| Current Channel | 2612 | 20729.20116 | December 24, 2026 |\n| Monthly Enterprise Channel | 2611 | 20625.20254 |\n| Monthly Enterprise Channel | 2610 | 20527.20296 |\n" +
		"| Semi-Annual Enterprise Channel<br>(receives Monthly Enterprise Channel builds) | 2611 | 20625.20254 |\n\n## Version History\n| Current Channel | 1 | 9.9 |\n"
	for channel, want := range map[string]string{"Current Channel": "20729.20116", "Monthly Enterprise Channel": "20625.20254", "Semi-Annual Enterprise Channel": "20625.20254", "Beta": ""} {
		if got := officeNewest(page, channel); got != want {
			t.Errorf("%s: %q", channel, got)
		}
	}
	got := officeChannel(map[string]string{"CDNBaseUrl": "http://officecdn.microsoft.com/pr/492350f6-3a01-4f97-b9c0-c7c6ddf67d60",
		"UpdateChannel": "http://officecdn.microsoft.com/pr/55336B82-A18D-4DD6-B5F6-9E5095C314A6"})
	if got != "Monthly Enterprise Channel" {
		t.Error("the channel the computer is set to counts, not the one it was installed from:", got)
	}
}
