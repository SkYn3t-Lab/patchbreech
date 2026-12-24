// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import "io/fs"

// sameOwner has nothing to do on Windows, where a new file takes its
// access from its folder.
func sameOwner(string, fs.FileInfo) error { return nil }
