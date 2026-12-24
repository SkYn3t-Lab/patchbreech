// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// guestsSettle is nothing: no other system restarts by itself after a
// restart to go on with an update.
const guestsSettle = 0

// startedAt is when this machine was started, and the zero time where that
// cannot be read, which is then the same before and after a restart.
func startedAt() time.Time {
	out, _ := exec.Command("sh", "-c", "sed -n 's/^btime //p' /proc/stat 2>/dev/null || true; sysctl -n kern.boottime 2>/dev/null | sed -n 's/.*[{ ]sec = \\([0-9]*\\).*/\\1/p'").Output()
	n, err := strconv.ParseInt(firstLine(strings.TrimSpace(string(out))), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func installing(context.Context) bool { return false }

func restartNow(ctx context.Context) error {
	return exec.CommandContext(ctx, "shutdown", "-r", "now").Run()
}

func localGuests() guestHost { return libvirtGuests{Local{}} }
