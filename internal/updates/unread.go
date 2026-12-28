// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A scan reads a list some other program printed for people. Such a list
// can hold a line the reader has never seen: a row printed another way, or
// something a plugin wrote into the middle. A reader that stops there, or
// passes it by without a word, reports a short list that looks whole.
//
// So every reader of such a list reads on past a line it does not
// understand, and counts it here. Each knows the lines its program prints
// that are not rows (headings, blank lines, the lines of a summary), from
// that program's real output, and those are not counted: a note on every
// scan would teach people to pass it by.

// unread is the lines of one list that its reader did not understand.
type unread struct {
	n     int
	first []string
}

// add counts a line, and keeps the first few as they were printed, cleaned
// as any printed line is before it is shown.
func (u *unread) add(line string) {
	u.n++
	if len(u.first) < 3 {
		line = terminalCodes.ReplaceAllString(line, "")
		if i := strings.LastIndex(strings.TrimRight(line, "\r"), "\r"); i >= 0 {
			line = line[i+1:]
		}
		line = strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return ' '
			}
			return r
		}, line)
		u.first = append(u.first, text.Clip(strings.Join(strings.Fields(line), " "), 120))
	}
}

// Say writes one line to the log for a scan that met such lines, which a
// device's page shows. It says nothing for a list that was read whole.
func (u unread) Say(kind string, read int) {
	if u.n == 0 {
		return
	}
	logs.Logf("warn", "The list of updates held lines that could not be read; what could be read is reported", "kind", kind, "lines", u.n, "read", read, "first", strings.Join(u.first, " | "))
}
