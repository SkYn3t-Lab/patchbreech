// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package model

// HeldLong is how long a held name, and the word on why, may be: both
// have to fit into what a portal keeps of why an update is held back.
const HeldLong = 100

// NoRestartWords is what a restart step says when it found no restart
// required and so began none. The portal counts a restart by it.
const NoRestartWords = "No restart is required."

// CheckRepairedWords begins what a check says that did not hold until
// its repair had run. The portal knows it by them.
const CheckRepairedWords = "It did not hold, and was repaired."
