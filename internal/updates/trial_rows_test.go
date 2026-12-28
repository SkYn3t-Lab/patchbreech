// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"reflect"
	"testing"
)

// In the table dnf prints before it asks whether to go ahead, a name too
// wide for its column stands alone on its line, with the rest of the row
// on the next line, further in. That package is read with the others. The
// table is in the shape dnf's own code prints it; the long names are made
// up, and so is the line about a package being replaced, which dnf prints
// further in and which is no row.
func TestParseDnfTransactionWithANameOnItsOwnLine(t *testing.T) {
	out := `Dependencies resolved.
================================================================================
 Package                         Arch     Version                Repo      Size
================================================================================
Upgrading:
 glibc                           x86_64   2.34-275.el9_8         baseos   2.0 M
 a-package-with-a-name-far-too-long-for-its-column
                                 noarch   2.0-1                  extras   6.1 k
     replacing  an-older-package.noarch 1.0-1
 zlib                            x86_64   1.2.13-2.el9           baseos    93 k
Installing dependencies:
 another-name-that-is-wider-than-the-column-allows
                                 x86_64   1.4-2.el9              baseos    12 k
 a-name-alone-with-nothing-under-it

Transaction Summary
================================================================================
Upgrade  3 Packages
`
	want := []string{
		"glibc", "glibc.x86_64",
		"a-package-with-a-name-far-too-long-for-its-column", "a-package-with-a-name-far-too-long-for-its-column.noarch",
		"zlib", "zlib.x86_64",
		"another-name-that-is-wider-than-the-column-allows", "another-name-that-is-wider-than-the-column-allows.x86_64",
	}
	if got := parseDnfTransaction(out); !reflect.DeepEqual(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}
