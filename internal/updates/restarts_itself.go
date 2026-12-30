// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// Some systems restart by themselves at the end of their update: OPNsense and
// pfSense. The connection the update was started through ends with that, which
// says nothing of how it went. So the device is waited for, and asked again.

// restartWaits is how often such a device is asked whether it is back, how long
// it may go on answering before it is taken not to restart after all, and how
// long it may stay away.
var restartWaits = struct{ every, begins, most time.Duration }{10 * time.Second, 2 * time.Minute, 20 * time.Minute}

// upFor is for how many seconds a machine has been up, by the age of its first
// process. The time it was started at would not do: that moves when the clock is
// set. Less than 0 is no answer.
func upFor(ctx context.Context, x hostos.Executor) int {
	ask, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := x.Run(ask, "ps", "-o", "etimes=", "-p", "1")
	n, bad := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || bad != nil {
		return -1
	}
	return n
}

// restartedItself waits for a device that had been up for so many seconds at a
// moment before its update. It says whether the device has restarted since and
// answers again. An error is a device that went away and stayed away.
func restartedItself(ctx context.Context, x hostos.Executor, up int, at time.Time) (bool, error) {
	began, gone := time.Now(), false
	for time.Since(began) < restartWaits.most {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(restartWaits.every):
		}
		now := upFor(ctx, x)
		switch {
		case now < 0:
			gone = true
		case up < 0 && gone, up >= 0 && now+10 < up+int(time.Since(at).Seconds()):
			return true, nil
		case time.Since(began) > restartWaits.begins:
			return false, nil
		}
	}
	return false, errors.New("the device has not answered since its update, which restarts it")
}
