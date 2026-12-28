// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Keeping a fleet from arriving all at once. Agents that were started
// together, by one roll-out or by a portal coming back after an hour away,
// would otherwise scan, report and ask for work in the same second for
// ever. So every wait an agent makes has a random part, and the portal
// takes in only so many reports at a time and tells the rest when to come
// back, which they then do, each at a moment of its own.

// firstScanAfter is how long an agent waits before its first scan. One
// that has just enrolled, or was asked for a single scan, has a person
// watching and does not wait. Any other start is put off by up to a
// sixtieth of the interval and never more than a minute: long enough to
// take a fleet started together out of step, short enough that nobody
// restarting one agent wonders where it is.
func firstScanAfter(interval time.Duration, enrolledNow, once bool) time.Duration {
	if enrolledNow || once {
		return 0
	}
	return time.Duration(float64(min(interval/60, time.Minute)) * cron.Rand())
}

// retryAfter is how long an answer asks to be left alone, from its
// Retry-After header in seconds; nothing when it does not say, and an hour
// at the most, whatever it says.
func retryAfter(h http.Header) time.Duration {
	n, err := strconv.Atoi(h.Get("Retry-After"))
	if err != nil || n < 1 {
		return 0
	}
	return min(time.Duration(n)*time.Second, time.Hour)
}

// askedToWait is how long the portal asked this agent to wait, when what
// went wrong was the portal saying so, with up to half as much again so
// that agents told the same thing do not come back together.
func askedToWait(err error) time.Duration {
	var no *updates.PortalNo
	if !errors.As(err, &no) || no.Wait <= 0 {
		return 0
	}
	return no.Wait + time.Duration(float64(no.Wait/2)*cron.Rand())
}
