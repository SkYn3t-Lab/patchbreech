// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

// Package text holds what makes words fit for a page or a line of the log.
package text

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Clip cuts a text to at most n bytes.
func Clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Plural is a number with its word, which takes an s unless there is one.
func Plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// Ago says how long ago something was.
func Ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return Plural(int(d.Minutes()), "minute") + " ago"
	case d < 48*time.Hour:
		return Plural(int(d.Hours()), "hour") + " ago"
	}
	return Plural(int(d.Hours()/24), "day") + " ago"
}

// FirstLine is a text up to its first line break.
func FirstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// ClipWords holds words written for a person to a number of bytes, as clip
// does, and never cuts them without saying so: what is kept of words that
// were too long ends with three dots, inside the limit, so that a reader
// knows some are missing. It cuts between characters, not inside one.
func ClipWords(s string, n int) string {
	const more = " ..."
	if len(s) <= n {
		return s
	}
	if n <= len(more) {
		return Clip(s, n)
	}
	cut := n - len(more)
	// A byte that continues a character is not where one begins.
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + more
}

// SortedKeys is the keys of a map in order.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
