// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package hostos

import "os"

// PrivateFolder makes an empty folder that only its maker can open.
func PrivateFolder() (string, error) { return os.MkdirTemp("", "patchbreech-") }
