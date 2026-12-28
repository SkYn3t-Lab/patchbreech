// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import "os"

// startAgain ends the program without a word to the service manager, which
// takes that for a failure and starts the service again within a minute, as
// "patchbreech install" and the installer set it up to. It is replaced in
// tests.
var startAgain = func(string) { os.Exit(1) }
