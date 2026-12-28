// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"context"
	"runtime"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// askSignedIn asks on Linux. FreeBSD and macOS have no way built here, and
// nothing waits on them.
func askSignedIn(ctx context.Context, words string, wait time.Duration, mayPutOff bool) (bool, string, error) {
	if runtime.GOOS != "linux" {
		return false, "", nil
	}
	return askLinux(ctx, hostos.Local{}, words, wait, mayPutOff)
}
