// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"sync"

	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// Build names this very program: its version and the start of the hash of
// its own file. Two programs of one version differ in it, so a page or an
// icon that an older program started can tell that it was replaced.
var Build = sync.OnceValue(func() string {
	name, err := os.Executable()
	if err != nil {
		return version.Version
	}
	f, err := os.Open(name)
	if err != nil {
		return version.Version
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return version.Version
	}
	return version.Version + "-" + hex.EncodeToString(h.Sum(nil)[:6])
})
