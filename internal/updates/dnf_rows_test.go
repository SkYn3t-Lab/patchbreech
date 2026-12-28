// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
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

// The list as the machine printed it when it was cut at 187: a second
// repository had published two packages with long names, the columns
// narrowed, and two rows were broken, one after its version and one after
// its name.
//
// The thirteen lines of testdata/dnf-check-update-rocky9-broken-rows.txt
// are as printed by dnf on Rocky Linux 9 in that state, with their spacing:
// lines 187 to 190 of that listing (mdadm, microcode_ctl on two lines,
// mokutil), 214 and 215 (the two packages of the second repository), 221
// to 224 (policycoreutils, policycoreutils-python-utils on two lines,
// polkit), 295 (yum), 296 (the heading) and 297. No whole copy of that
// listing was kept. So they are set here at those places into the capture
// of the same machine taken without the second repository, whose other
// rows are as printed then, in the wider columns of that day.
//
// All 292 updates are read, the two the machine was being asked for among
// them, and no line is counted as not read.
func TestDnfListAsPrintedWhenItWasCut(t *testing.T) {
	raw, err := os.ReadFile("testdata/dnf-check-update-rocky9-broken-rows.txt")
	if err != nil {
		t.Fatal(err)
	}
	real := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(real) != 13 || real[11] != "Obsoleting Packages" {
		t.Fatalf("the lines as printed are %d, and the twelfth is %q", len(real), real[len(real)-2])
	}
	// The row of each of these in the capture gives way to the lines as
	// printed; the two new rows go in before the first of the third group.
	in := map[string][]string{
		"mdadm.x86_64":                        real[0:1],
		"microcode_ctl.noarch":                real[1:3],
		"mokutil.x86_64":                      real[3:4],
		"policycoreutils.x86_64":              real[6:7],
		"policycoreutils-python-utils.noarch": real[7:9],
		"polkit.x86_64":                       real[9:10],
		"yum.noarch":                          real[10:11],
	}
	var lines []string
	for _, line := range strings.Split(rockyList(t), "\n") {
		name := ""
		if f := strings.Fields(line); len(f) == 3 && line[0] != ' ' {
			name = f[0]
		}
		if name == "pciutils-libs.x86_64" {
			// The first row after the two new ones, by the alphabet.
			lines = append(lines, real[4:6]...)
		}
		if as, ok := in[name]; ok && len(lines) < 296 {
			lines = append(lines, as...)
			continue
		}
		lines = append(lines, line)
	}
	// The lines stand where the machine printed them.
	for at, want := range map[int]string{188: real[1], 189: real[2], 214: real[4], 215: real[5], 222: real[7], 223: real[8], 296: real[11]} {
		if lines[at-1] != want {
			t.Fatalf("line %d of the listing is %q, want %q", at, lines[at-1], want)
		}
	}
	found, odd := readDnfCheck(strings.Join(lines, "\n"))
	if len(found) != 292 || odd.n != 0 {
		t.Errorf("read %d updates of 292, with %d lines not read: %q", len(found), odd.n, odd.first)
	}
	for name, version := range map[string]string{
		"microcode_ctl.noarch":                "4:20260210-1.20260812.1.el9_8",
		"mokutil.x86_64":                      "2:0.7.2-4.el9",
		"patchbreech-test-broken-pre.noarch":  "2.0-1",
		"patchbreech-test-good-pre.noarch":    "2.0-1",
		"policycoreutils-python-utils.noarch": "3.6-5.el9",
		"polkit.x86_64":                       "0.117-14.el9",
		"yum.noarch":                          "4.14.0-34.el9_8.rocky.0.1",
	} {
		if found[name] != version {
			t.Errorf("%s is read as %q, want %q", name, found[name], version)
		}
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
	defer logs.Reset()
	dir := t.TempDir()
	if err := logs.Setup("agent", "warn", dir, 90); err != nil {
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
