// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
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
		return nil, cron.Around(5*time.Minute, 0.5)
	}
	defer in.waiting.Add(-1)
	t := time.NewTimer(reportWait)
	defer t.Stop()
	select {
	case in.turns <- struct{}{}:
		return leave, 0
	case <-t.C:
		return nil, cron.Around(time.Minute, 0.5)
	case <-ctx.Done():
		return nil, cron.Around(time.Minute, 0.5)
	}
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
