// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package cron

import (
	"testing"
	"time"
	_ "time/tzdata" // as the program itself carries them: Windows has none
)

func TestCronNext(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 10, 6, 23, 50, 0, 0, ny) // a Tuesday
	for spec, want := range map[string]time.Time{
		"0 0 5 * * *":     time.Date(2026, 10, 7, 5, 0, 0, 0, ny),
		"0 */5 * * * *":   time.Date(2026, 10, 6, 23, 55, 0, 0, ny),
		"30 15 4 1 * *":   time.Date(2026, 11, 1, 4, 15, 30, 0, ny),
		"0 0 2 * * 3":     time.Date(2026, 10, 7, 2, 0, 0, 0, ny),
		"0 0 2 * * 7":     time.Date(2026, 10, 11, 2, 0, 0, 0, ny),
		"0 0 0 13 * 5":    time.Date(2026, 10, 9, 0, 0, 0, 0, ny), // Friday comes before the 13th
		"0 0 12 29 2 *":   time.Date(2028, 2, 29, 12, 0, 0, 0, ny),
		"0 10-12 6 * 1 1": time.Date(2027, 1, 4, 6, 10, 0, 0, ny),
	} {
		c, err := Parse(spec)
		if err != nil {
			t.Errorf("%q: %v", spec, err)
			continue
		}
		if got := c.Next(from); !got.Equal(want) {
			t.Errorf("%q: next = %v, want %v", spec, got, want)
		}
	}
	if c, _ := Parse("0 0 0 31 2 *"); !c.Next(from).IsZero() {
		t.Error("the 31st of February should never match")
	}
	for _, bad := range []string{"0 5 * * *", "60 * * * * *", "* * * * * 8", "a * * * * *", "*/0 * * * * *"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}
