// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// Keeping a fleet from arriving all at once. Agents that were started
// together, by one roll-out or by a portal coming back after an hour away,
// would otherwise scan, report and ask for work in the same second for
// ever. So every wait an agent makes has a random part, and the portal
// takes in only so many reports at a time and tells the rest when to come
// back, which they then do, each at a moment of its own.

// paceRand gives the random part of a wait, from 0 up to 1. Tests put a
// fixed one in its place.
var paceRand = rand.Float64

// around is a wait of d, give or take the part of it named.
func around(d time.Duration, part float64) time.Duration {
	if d <= 0 {
		return d
	}
	return time.Duration(float64(d) * (1 - part + 2*part*paceRand()))
}

// halfTo is a wait between half of d and all of it.
func halfTo(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.5 + 0.5*paceRand()))
}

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
	return time.Duration(float64(min(interval/60, time.Minute)) * paceRand())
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
	return no.Wait + time.Duration(float64(no.Wait/2)*paceRand())
}

// The portal's side: how many reports are read and taken in at once, how
// many more may wait their turn, and for how long. A report can be several
// megabytes, so these bound what a flood of them costs in memory; a report
// that is waiting has not been read yet and costs almost nothing. They are
// variables only so that a test can make them small.
var (
	reportsAtOnce        = 8
	reportsWaiting int64 = 2000
	reportWait           = 20 * time.Second
)

// intake hands out turns to take a report in.
type intake struct {
	turns   chan struct{}
	waiting atomic.Int64
}

func newIntake() *intake { return &intake{turns: make(chan struct{}, reportsAtOnce)} }

// enter waits for a turn. With one, leave gives it back. Without one, the
// report is to be refused, and comeBack is when its sender should try
// again: sooner when it only waited too long, later when too many were
// waiting already, and never the same for two senders.
func (in *intake) enter(ctx context.Context) (leave func(), comeBack time.Duration) {
	leave = func() { <-in.turns }
	select {
	case in.turns <- struct{}{}:
		return leave, 0
	default:
	}
	if in.waiting.Add(1) > reportsWaiting {
		in.waiting.Add(-1)
		return nil, around(5*time.Minute, 0.5)
	}
	defer in.waiting.Add(-1)
	t := time.NewTimer(reportWait)
	defer t.Stop()
	select {
	case in.turns <- struct{}{}:
		return leave, 0
	case <-t.C:
		return nil, around(time.Minute, 0.5)
	case <-ctx.Done():
		return nil, around(time.Minute, 0.5)
	}
}
