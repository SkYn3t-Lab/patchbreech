// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"strings"
	"testing"
	"time"
)

// The Devices page's list in each order it can be asked for.
func TestDevicesSorted(t *testing.T) {
	now := time.Now()
	rows := []deviceRow{
		{Name: "alpha", Reported: true, At: now.Add(-time.Hour), Pending: 2, Security: 0},
		{Name: "bravo", Reported: false},
		{Name: "charlie", Reported: true, At: now.Add(-48 * time.Hour), Pending: 9, Security: 1},
		{Name: "delta", Reported: true, At: now.Add(-time.Minute), Pending: 2, Security: 3},
	}
	names := func(l []deviceRow) string {
		var out []string
		for _, r := range l {
			out = append(out, r.Name)
		}
		return strings.Join(out, " ")
	}
	for by, want := range map[string]string{
		"":         "alpha bravo charlie delta",
		"nonsense": "alpha bravo charlie delta",
		"pending":  "charlie alpha delta bravo",
		"security": "delta charlie alpha bravo",
		"seen":     "bravo charlie alpha delta",
	} {
		got, said := devicesSorted(rows, by)
		if names(got) != want {
			t.Errorf("by %q the devices are %s, and should be %s", by, names(got), want)
		}
		if (by == "" || by == "nonsense") != (said == "") {
			t.Errorf("by %q the order is said to be %q", by, said)
		}
	}
	if names(rows) != "alpha bravo charlie delta" {
		t.Error("putting the devices in an order changed the list it was given")
	}
}
