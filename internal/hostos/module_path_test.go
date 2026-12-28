// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import "testing"

func TestWindowsPowerShellIsNotGivenTheModulesOfPowerShell7(t *testing.T) {
	const own = `C:\Program Files\WindowsPowerShell\Modules;C:\Windows\system32\WindowsPowerShell\v1.0\Modules`
	for given, want := range map[string]string{
		`C:\Users\ann\Documents\PowerShell\Modules;C:\Program Files\PowerShell\Modules;c:\program files\powershell\7\Modules;` + own: own,
		`C:\Program Files\WindowsApps\Microsoft.PowerShell_7.6.2.0_x64__8wekyb3d8bbwe\Modules;` + own + `;D:\Our Modules`:            own + `;D:\Our Modules`,
		`C:\Users\ann\Documents\WindowsPowerShell\Modules;` + own:                                                                    `C:\Users\ann\Documents\WindowsPowerShell\Modules;` + own,
		`C:\Program Files\PowerShell\7\Modules`:                                                                                      ``,
		``:                                                                                                                           ``,
	} {
		if got := windowsModules(given); got != want {
			t.Errorf("%s\n gives %s\n  want %s", given, got, want)
		}
	}
}
