// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import "testing"

// A click opens the small window only once a second click can no longer come;
// a double click opens the full one and the click it began with opens nothing.
func TestAClickAndADoubleClickAreToldApart(t *testing.T) {
	const within = 500
	var c clicks
	if got := c.on(iconClicked, 1000, within); got != doWait {
		t.Fatalf("a click must wait for a second one, got %d", got)
	}
	if got := c.on(iconWaitOver, 1500, within); got != doClick {
		t.Fatalf("a click nobody followed is a click, got %d", got)
	}
	if got := c.on(iconWaitOver, 1600, within); got != doNothing {
		t.Fatalf("a wait that ends twice does one thing, got %d", got)
	}

	c = clicks{}
	c.on(iconClicked, 2000, within)
	if got := c.on(iconClickedTwice, 2200, within); got != doTwice {
		t.Fatalf("a second click in time is a double click, got %d", got)
	}
	if got := c.on(iconClicked, 2210, within); got != doNothing {
		t.Fatalf("the double click's own second click opens nothing, got %d", got)
	}
	if got := c.on(iconWaitOver, 2500, within); got != doNothing {
		t.Fatalf("the wait of a double click's first click opens nothing, got %d", got)
	}
	if got := c.on(iconClicked, 4000, within); got != doWait {
		t.Fatalf("a later click is a click again, got %d", got)
	}
	if got := c.on(iconWaitOver, 4500, within); got != doClick {
		t.Fatalf("and it opens the small window, got %d", got)
	}
}
