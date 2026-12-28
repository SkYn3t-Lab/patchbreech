// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import "testing"

func TestTheMachinesPathKeepsEveryOtherEntry(t *testing.T) {
	const dir = `C:\Program Files\patchbreech`
	for _, c := range []struct {
		name, path, with string
		added            bool
	}{
		{"added at the end", `%SystemRoot%\system32;%SystemRoot%;C:\Program Files\Git\cmd`, `%SystemRoot%\system32;%SystemRoot%;C:\Program Files\Git\cmd;` + dir, true},
		{"a PATH that ends in a semicolon keeps it", `%SystemRoot%\system32;`, `%SystemRoot%\system32;;` + dir, true},
		{"there already", `C:\a;` + dir + `;C:\b`, `C:\a;` + dir + `;C:\b`, false},
		{"there in another case, with a backslash", `C:\a;c:\program files\PATCHBREECH\;C:\b`, `C:\a;c:\program files\PATCHBREECH\;C:\b`, false},
		{"there in quotes", `C:\a;"` + dir + `"`, `C:\a;"` + dir + `"`, false},
		{"a folder that only begins like it is another", dir + `-old;C:\b`, dir + `-old;C:\b;` + dir, true},
	} {
		got, added := pathWith(c.path, dir)
		if got != c.with || added != c.added {
			t.Errorf("%s: pathWith gave %q, %v; want %q, %v", c.name, got, added, c.with, c.added)
		}
		// What was added is taken out again, and the PATH is as it was.
		if c.added {
			if back, changed := pathWithout(got, dir); !changed || back != c.path {
				t.Errorf("%s: taken out again it is %q, want %q", c.name, back, c.path)
			}
		}
	}
	for _, c := range []struct {
		name, path, without string
		changed             bool
	}{
		{"not there", `C:\a;C:\b`, `C:\a;C:\b`, false},
		{"in the middle, the others in their order", `C:\a;` + dir + `;%USERPROFILE%\bin;C:\b`, `C:\a;%USERPROFILE%\bin;C:\b`, true},
		{"an empty entry of somebody's stays", `C:\a;;C:\b;` + dir, `C:\a;;C:\b`, true},
		{"with a quoted entry, only the end is cut", `"C:\odd;name";C:\b;` + dir, `"C:\odd;name";C:\b`, true},
		{"with a quoted entry and not at the end, nothing is touched", `C:\b;` + dir + `;"C:\odd;name"`, `C:\b;` + dir + `;"C:\odd;name"`, false},
		{"no folder named", `C:\a;C:\b`, `C:\a;C:\b`, false},
	} {
		d := dir
		if c.name == "no folder named" {
			d = ""
		}
		got, changed := pathWithout(c.path, d)
		if got != c.without || changed != c.changed {
			t.Errorf("%s: pathWithout gave %q, %v; want %q, %v", c.name, got, changed, c.without, c.changed)
		}
	}
}
