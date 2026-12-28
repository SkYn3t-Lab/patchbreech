// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"os"
	"runtime"
	"strings"
)

// LeaveModulesOfPowerShell7 takes the module folders of PowerShell 7 out of
// this process's environment. PowerShell 7 hands them to every program it
// starts, and Windows PowerShell, started by that program, would look there
// first and fail to load even its own basic commands. PowerShell 7 takes
// them out only for a Windows PowerShell it starts itself. It puts its own
// folders back whenever it starts, so it loses nothing by this.
func LeaveModulesOfPowerShell7() {
	const name = "PSModulePath"
	if was, set := os.LookupEnv(name); set && runtime.GOOS == "windows" {
		os.Setenv(name, windowsModules(was))
	}
}

// windowsModules is a list of module folders without those of PowerShell 7:
// a person's, all users', and the one beside the program itself, which can
// have come from the Microsoft Store.
func windowsModules(list string) string {
	var kept []string
	for _, folder := range strings.Split(list, ";") {
		of7 := false
		for _, part := range strings.FieldsFunc(strings.ToLower(folder), func(c rune) bool { return c == '\\' || c == '/' }) {
			of7 = of7 || part == "powershell" || strings.HasPrefix(part, "microsoft.powershell_") || strings.HasPrefix(part, "microsoft.powershellpreview_")
		}
		if folder != "" && !of7 {
			kept = append(kept, folder)
		}
	}
	return strings.Join(kept, ";")
}
