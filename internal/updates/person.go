// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

// person is somebody with an account on this machine.
type person struct {
	SignedIn bool
	Session  uint32 // which session is theirs, when they are signed in
	Name     string // the account's name, with its domain or machine before it
	SID      string

	// AtDesk has a logon without a password count as one at the machine
	// (logOnWithoutPassword).
	AtDesk bool
}
