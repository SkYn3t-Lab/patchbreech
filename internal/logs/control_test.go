// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"strings"
	"testing"
)

// A value somebody else chose, such as the path of a request, never puts a
// character into a line that draws over it or cuts it in two.
func TestAControlCharacterIsNeverWrittenRaw(t *testing.T) {
	for _, value := range []string{
		"/a\rtime", "/a\x1b[2K", "/a\x00b", "/a\x7fb", "/a\u2028b", "/a\nb", "/a\tb", "/a\u0085b",
	} {
		line := logFormat("info", "Request", "path", value)
		if strings.ContainsFunc(line, func(r rune) bool { return r < ' ' || r == 0x7f || r == 0x85 || r == 0x2028 }) {
			t.Errorf("%q is written raw: %q", value, line)
		}
		if !strings.Contains(line, ` path="/a`) {
			t.Errorf("%q is not quoted: %q", value, line)
		}
	}
	// What needs no quotes still has none.
	if line := logFormat("info", "Request", "path", "/devices/abc", "status", 200); !strings.HasSuffix(line, " path=/devices/abc status=200") {
		t.Errorf("a plain value changed: %q", line)
	}
	if line := logFormat("info", "Request", "note", "key build of ann"); !strings.HasSuffix(line, ` note="key build of ann"`) {
		t.Errorf("a value with spaces changed: %q", line)
	}
}

// A line of a device's own log stays one line, whatever the device sent.
func TestALineOfAnotherMachineStaysOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain words":                     "plain words",
		"two\nlines":                      "two lines",
		"back\rto the start":              "back to the start",
		"an escape \x1b[31mred":           "an escape  [31mred",
		"a\ttab stays":                    "a\ttab stays",
		"nothing\x00here":                 "nothing here",
		"a line\u2028separator":           "a line separator",
		"caf\u00e9 and \u65e5\u672c stay": "caf\u00e9 and \u65e5\u672c stay",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
}
