// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package cron

import (
	"math/rand/v2"
	"time"
)

// Rand gives the random part of a wait, from 0 up to 1. Tests put a
// fixed one in its place.
var Rand = rand.Float64

// Around is a wait of d, give or take the part of it named.
func Around(d time.Duration, part float64) time.Duration {
	if d <= 0 {
		return d
	}
	return time.Duration(float64(d) * (1 - part + 2*part*Rand()))
}

// HalfTo is a wait between half of d and all of it.
func HalfTo(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.5 + 0.5*Rand()))
}
