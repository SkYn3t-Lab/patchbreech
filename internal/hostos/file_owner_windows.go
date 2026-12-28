// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: BUSL-1.1

package hostos

import "io/fs"

// SameOwner has nothing to do on Windows, where a new file takes its
// access from its folder.
func SameOwner(string, fs.FileInfo) error { return nil }
