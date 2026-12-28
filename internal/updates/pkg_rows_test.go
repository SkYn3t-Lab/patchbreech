// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"strings"
	"testing"
)

// What pkg printed on FreeBSD 15 before an upgrade, as far as its summary:
// the list a dry run prints too. Every line of it is a row or a line the
// reader knows, so nothing is counted as not read.
func TestPkgListAsPrintedHasNothingUnread(t *testing.T) {
	for _, file := range []string{"testdata/pkg-failed-pre.txt", "testdata/pkg-failed-post.txt"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		list, _, ok := strings.Cut(string(raw), "\n[1/")
		if !ok || !strings.Contains(list, "Installed packages to be UPGRADED:") || !strings.Contains(list, "Number of packages to be upgraded: 2") {
			t.Fatalf("%s does not hold the list this test reads", file)
		}
		found, odd := readPkg(list)
		if len(found) != 2 || odd.n != 0 {
			t.Errorf("%s: read %d updates of 2, with %d lines not read: %q", file, len(found), odd.n, odd.first)
		}
	}
	// And the longer list of the older test, with every kind of section.
	long := "Checking for upgrades (173 candidates): .......... done\n" +
		"Processing candidates (173 candidates): .......... done\n" +
		"The following 5 package(s) will be affected (of 0 checked):\n\n" +
		"New packages to be INSTALLED:\n\tlibnghttp3: 1.9.0 [FreeBSD-ports]\n\n" +
		"Installed packages to be UPGRADED:\n\tcurl: 8.14.1 -> 8.16.0 [FreeBSD-ports]\n\n" +
		"Installed packages to be REINSTALLED:\n\tpkg-2.7.5 (ABI changed)\n\n" +
		"Number of packages to be installed: 1\nNumber of packages to be upgraded: 1\n\n" +
		"The process will require 3 MiB more space.\n606 MiB to be downloaded.\n"
	if found, odd := readPkg(long); len(found) != 1 || odd.n != 0 {
		t.Errorf("the longer list: read %d updates of 1, with %d lines not read: %q", len(found), odd.n, odd.first)
	}
	if found, odd := readPkg("Your packages are up to date.\n"); len(found) != 0 || odd.n != 0 {
		t.Errorf("nothing pending: %d updates, %d lines not read", len(found), odd.n)
	}
}

// A line at the margin in the middle of the updates, which is neither a
// heading nor one of pkg's own lines, once ended the section: every update
// after it was lost. It is counted and the rows after it are read, as is a
// row under the heading that is not in a row's shape. The section still
// ends at the next heading.
func TestPkgListWithALineThatIsNotARow(t *testing.T) {
	out := "Installed packages to be UPGRADED:\n" +
		"\tcurl: 8.14.1 -> 8.16.0 [FreeBSD-ports]\n" +
		"Something a plugin wrote in the middle of the list\n" +
		"\tsudo: 1.9.16 -> 1.9.17 [FreeBSD-ports]\n" +
		"\ta row with no versions\n" +
		"\tzsh: 5.9 -> 5.9_1 [FreeBSD-ports]\n\n" +
		"Installed packages to be DOWNGRADED:\n" +
		"\tbash: 5.3 -> 5.2 [FreeBSD-ports]\n"
	found, odd := readPkg(out)
	var names []string
	for _, u := range found {
		names = append(names, u.Name)
	}
	if strings.Join(names, " ") != "curl sudo zsh" {
		t.Errorf("read %q", names)
	}
	if odd.n != 2 || !strings.Contains(odd.first[0], "Something a plugin wrote") || odd.first[1] != "a row with no versions" {
		t.Errorf("%d lines not read: %q", odd.n, odd.first)
	}
}
