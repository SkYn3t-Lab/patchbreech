// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

// person is somebody signed in to this machine.
type person struct {
	Session uint32
	Name    string // the account's name, with its domain or machine before it
	SID     string
}
