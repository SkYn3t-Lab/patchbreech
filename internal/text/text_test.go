// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package text

import "testing"

func TestTheTextOfAFile(t *testing.T) {
	for in, want := range map[string]string{
		"":                            "",
		"plain":                       "plain",
		"caf\u00e9":                   "caf\u00e9",
		"\xef\xbb\xbfmarked":          "marked",
		"\xff\xfea\x00\xe9\x00\n\x00": "a\u00e9\n",
		"\xfe\xff\x00a\x00\xe9":       "a\u00e9",
		"\xff\xfe\x3d\xd8\x00\xde":    "\U0001F600",
		"\xff\xfea\x00b":              "a", // cut in the middle of a character
		"\xff\xfe":                    "",
	} {
		if got := string(OfFile([]byte(in))); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
