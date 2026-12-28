// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

// Ran is told how one container of a run fared: its name, what was done
// ("updated", "available", "skipped" or "fresh") and the error, or for a
// container passed over, the reason.
type Ran func(name, outcome string, err error)

func (r Ran) tell(name, outcome string, err error) {
	if r != nil {
		r(name, outcome, err)
	}
}
