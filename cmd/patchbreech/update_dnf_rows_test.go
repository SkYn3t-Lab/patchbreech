// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"strings"
	"testing"
)

// rockyList is what "dnf -q check-update" printed on a Rocky Linux 9
// machine with no terminal: a blank line, 290 rows, the heading of the
// obsoleting packages and their 28 lines.
func rockyList(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/dnf-check-update-rocky9.txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The list as dnf printed it is read whole, and nothing of it is counted
// as not read: the blank line, the heading of the obsoleting packages and
// the indented lines under it are all lines the reader knows.
func TestDnfListAsPrinted(t *testing.T) {
	found, odd := readDnfCheck(rockyList(t))
	if len(found) != 290 || odd.n != 0 {
		t.Fatalf("read %d updates of 290, with %d lines not read: %q", len(found), odd.n, odd.first)
	}
	if found["microcode_ctl.noarch"] != "4:20260210-1.20260812.1.el9_8" || found["yum.noarch"] != "4.14.0-34.el9_8.rocky.0.1" {
		t.Errorf("microcode_ctl is %q and yum is %q", found["microcode_ctl.noarch"], found["yum.noarch"])
	}
	// Where the old reader stopped is where this one stops reading rows
	// too, by the heading and not by chance: the same rows, no more.
	above := strings.SplitN(rockyList(t), "Obsoleting Packages", 2)[0]
	if rows := len(strings.Split(strings.TrimSpace(above), "\n")); rows != 290 {
		t.Errorf("the capture has %d rows above the heading", rows)
	}
}

// dnf breaks a row in two when a value is wider than its column, and one
// long name anywhere in the list narrows the columns of all the rest. Every
// row after the broken one was once lost: a machine reported 187 updates
// of 290. Broken any of the ways dnf's own code can break it, the row is
// read, and so is all that follows.
func TestDnfListWithARowBrokenInTwo(t *testing.T) {
	whole := rockyList(t)
	row := "microcode_ctl.noarch                  4:20260210-1.20260812.1.el9_8    baseos   \n"
	if !strings.Contains(whole, row) {
		t.Fatal("the capture does not hold the row this test breaks")
	}
	for name, broken := range map[string]string{
		"after the version": "microcode_ctl.noarch                       4:20260210-1.20260812.1.el9_8\n                                                                        baseos   \n",
		"after the name":    "microcode_ctl.noarch\n                                      4:20260210-1.20260812.1.el9_8    baseos   \n",
		"after each field":  "microcode_ctl.noarch\n                                      4:20260210-1.20260812.1.el9_8\n                                                                        baseos\n",
	} {
		found, odd := readDnfCheck(strings.Replace(whole, row, broken, 1))
		if len(found) != 290 || odd.n != 0 {
			t.Errorf("broken %s: read %d updates of 290, with %d lines not read: %q", name, len(found), odd.n, odd.first)
		}
		if found["microcode_ctl.noarch"] != "4:20260210-1.20260812.1.el9_8" || found["yum.noarch"] == "" {
			t.Errorf("broken %s: the broken row is %q, the last row %q", name, found["microcode_ctl.noarch"], found["yum.noarch"])
		}
	}
}

// The same, on the lines the machine really printed when its list was cut
// at 187. This waits for that capture: until the file is there the test
// says so and does nothing, rather than hold lines somebody made up.
func TestDnfListAsPrintedWhenItWasCut(t *testing.T) {
	raw, err := os.ReadFile("testdata/dnf-check-update-rocky9-broken-row.txt")
	if err != nil {
		t.Skip("waiting for testdata/dnf-check-update-rocky9-broken-row.txt: what dnf -q check-update printed on the machine whose list was cut")
	}
	found, odd := readDnfCheck(string(raw))
	if odd.n != 0 {
		t.Errorf("%d lines not read: %q", odd.n, odd.first)
	}
	if found["microcode_ctl.noarch"] == "" || found["yum.noarch"] == "" || len(found) < 290 {
		t.Errorf("read %d updates; microcode_ctl is %q and the last row, yum, is %q", len(found), found["microcode_ctl.noarch"], found["yum.noarch"])
	}
}

// A line the reader does not know is never where the reading stops. It is
// counted, the rows after it are read, and what dnf says of a kernel is
// known and not counted.
func TestDnfListWithALineThatIsNotARow(t *testing.T) {
	whole := rockyList(t)
	at := "mokutil.x86_64 "
	if !strings.Contains(whole, "\n"+at) {
		t.Fatal("the capture does not hold the row this test writes before")
	}
	strange := "Something a plugin wrote in the middle of the list\n"
	short := "half-a-row.x86_64\n"
	known := "Security: kernel-core-5.14.0-570.el9.x86_64 is an installed security update\nSecurity: kernel-core-5.14.0-503.el9.x86_64 is the currently running version\n"
	found, odd := readDnfCheck(strings.Replace(whole, "\n"+at, "\n"+strange+short+known+at, 1))
	if len(found) != 290 {
		t.Errorf("read %d updates of 290 around lines that are not rows", len(found))
	}
	if odd.n != 2 || len(odd.first) != 2 || !strings.Contains(odd.first[0], "Something a plugin wrote") || odd.first[1] != "half-a-row.x86_64" {
		t.Errorf("%d lines not read: %q", odd.n, odd.first)
	}
	// However many there are, all are counted and few are quoted.
	_, many := readDnfCheck(strings.Repeat(strange, 40))
	if many.n != 40 || len(many.first) != 3 {
		t.Errorf("forty unknown lines: %d counted, %d quoted", many.n, len(many.first))
	}
}

// One line of the log says a list could not all be read, with how many
// lines and the first of them; a list read whole says nothing.
func TestAListNotAllReadIsSaidInTheLog(t *testing.T) {
	defer logReset()
	dir := t.TempDir()
	if err := logSetup("agent", "warn", dir, 90); err != nil {
		t.Fatal(err)
	}
	dnfList("dnf", rockyList(t))
	dnfList("dnf", "curl.x86_64  8.5.0-1.el9  baseos\nA line \x1b[1mnobody\x1b[0m knows\tof\nzlib.x86_64  1.3-2.el9  baseos\n")
	said := ""
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		b, _ := os.ReadFile(dir + "/" + f.Name())
		said += string(b)
	}
	if strings.Count(said, "could not be read") != 1 {
		t.Fatalf("the log has %d such lines: %q", strings.Count(said, "could not be read"), said)
	}
	for _, want := range []string{"dnf", "A line nobody knows of"} {
		if !strings.Contains(said, want) {
			t.Errorf("the log's line does not hold %q: %q", want, said)
		}
	}
}
