// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import "testing"

func TestAServiceFindsTheProgramsOfPackages(t *testing.T) {
	const service, login = "/sbin:/bin:/usr/sbin:/usr/bin", "/usr/local/bin:/usr/local/sbin:/bin"
	for _, c := range []struct{ goos, path, want string }{
		{"dragonfly", service, service + ":/usr/local/sbin:/usr/local/bin"},
		{"freebsd", service, service + ":/usr/local/sbin:/usr/local/bin"},
		{"dragonfly", login, login},
		{"dragonfly", "", "/usr/local/sbin:/usr/local/bin"},
		{"linux", service, service},
		{"windows", `C:\Windows`, `C:\Windows`},
	} {
		if got := completePath(c.goos, c.path); got != c.want {
			t.Errorf("%s, %q gives %q, want %q", c.goos, c.path, got, c.want)
		}
	}
}
