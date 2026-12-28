// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

func AProgram() VendorProgram {
	return VendorProgram{Name: "tool", Path: "/usr/local/bin/tool", Repo: "team/tool", File: "tool_{version}.tar.gz", Sum: "checksums.txt", Member: "tool"}
}
