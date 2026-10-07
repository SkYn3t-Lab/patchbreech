// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	_ "embed"
	"strings"
)

// Which set of compliance checks a machine gets. There is one set for each
// kind of system, each with its own table, its own ids and its own
// catalogue name, and a machine is given the set for what it says it is.

//go:embed compliance_bsd_facts.sh
var complianceBSDScript string

//go:embed compliance_microsoft_facts.ps1
var complianceWindowsScript string

// complianceLocal lists the systems whose own machine can be checked.
var complianceLocal = map[string]bool{"linux": true, "freebsd": true, "windows": true}

// complianceUnixScript is what is run on a machine that has a shell: the
// facts script for the system it turns out to be, decided there, so that
// one run is enough for a device reached over SSH as well.
func complianceUnixScript() string {
	return "if [ \"$(uname -s 2>/dev/null)\" = FreeBSD ]; then\n" + complianceBSDScript + "\nelse\n" + complianceScript + "\nfi\n"
}

// complianceSet picks the checks for the system the facts came from. It
// returns no checks for a system there are none for.
func complianceSet(f facts) (catalogue string, checks []complianceCheck) {
	kernel, _ := f.ok("uname")
	switch strings.TrimSpace(kernel) {
	case "Linux":
		return complianceCatalogue, complianceChecks
	case "FreeBSD":
		return complianceBSDCatalogue, complianceBSDChecks
	case "Windows":
		return complianceWindowsCatalogue, complianceWindowsChecks
	}
	return "", nil
}
