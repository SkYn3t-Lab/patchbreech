// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: BUSL-1.1

//go:build !windows

package updates

import "context"

// KeepAtDesk is not there yet for this system.
func KeepAtDesk(ctx context.Context, sid, program string, args ...string) {}
