// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Two version orders, each written from its publisher's description of it:
// Debian's from the Debian Policy Manual (the "Version" control field) and
// Alpine's from the apk documentation. They are needed to tell which
// entries of a changelog, or of Alpine's security database, lie between
// the installed version and the one an update brings.

// debCompare orders two Debian versions: below zero when a is older, zero
// when they are the same, above zero when a is newer.
func debCompare(a, b string) int {
	ea, ua, ra := debSplit(a)
	eb, ub, rb := debSplit(b)
	if ea != eb {
		return ea - eb
	}
	if c := debPart(ua, ub); c != 0 {
		return c
	}
	return debPart(ra, rb)
}

// debSplit takes a version apart into its epoch, upstream version and
// Debian revision. No epoch counts as zero, no revision as an empty one.
func debSplit(v string) (epoch int, upstream, revision string) {
	if i := strings.Index(v, ":"); i >= 0 {
		epoch, _ = strconv.Atoi(v[:i])
		v = v[i+1:]
	}
	if i := strings.LastIndex(v, "-"); i >= 0 {
		return epoch, v[:i], v[i+1:]
	}
	return epoch, v, ""
}

// debOrder is where one character sorts in the non-digit parts: a tilde
// before everything, even the end; then the end; then letters; then the rest.
func debOrder(c byte, end bool) int {
	switch {
	case end:
		return 0
	case c == '~':
		return -1
	case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
		return int(c)
	}
	return int(c) + 256
}

// debPart compares two upstream versions or two revisions: a run of
// non-digits, then a run of digits as a number, and so on to the end.
func debPart(a, b string) int {
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		for (i < len(a) && !digit(a[i])) || (j < len(b) && !digit(b[j])) {
			var ca, cb int
			if i < len(a) && !digit(a[i]) {
				ca = debOrder(a[i], false)
			} else {
				ca = debOrder(0, true)
			}
			if j < len(b) && !digit(b[j]) {
				cb = debOrder(b[j], false)
			} else {
				cb = debOrder(0, true)
			}
			if ca != cb {
				return ca - cb
			}
			if i < len(a) && !digit(a[i]) {
				i++
			}
			if j < len(b) && !digit(b[j]) {
				j++
			}
		}
		si := i
		for i < len(a) && digit(a[i]) {
			i++
		}
		sj := j
		for j < len(b) && digit(b[j]) {
			j++
		}
		if c := numberCompare(a[si:i], b[sj:j]); c != 0 {
			return c
		}
	}
	return 0
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

// numberCompare orders two runs of digits as numbers of any length.
func numberCompare(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// An Alpine version is numbers joined by dots, an optional letter, any
// number of suffixes such as "_rc1" or "_p2", and a release such as "-r3".
var apkVersion = regexp.MustCompile(`^(\d+(?:\.\d+)*)([a-z]?)((?:_[a-z]+\d*)*)(?:-r(\d+))?$`)

// apkSuffix is where each suffix sorts against a version without one,
// which is zero: the first four come before it, the rest after.
var apkSuffix = map[string]int{"alpha": -4, "beta": -3, "pre": -2, "rc": -1, "cvs": 1, "svn": 2, "git": 3, "hg": 4, "p": 5}

// apkCompare orders two Alpine versions like debCompare. The second result
// is false when either is not a version this understands, and then nothing
// may be concluded from the first.
func apkCompare(a, b string) (int, bool) {
	ma, mb := apkVersion.FindStringSubmatch(a), apkVersion.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return 0, false
	}
	na, nb := strings.Split(ma[1], "."), strings.Split(mb[1], ".")
	for i := 0; i < len(na) || i < len(nb); i++ {
		if i >= len(na) {
			return -1, true
		}
		if i >= len(nb) {
			return 1, true
		}
		if c := numberCompare(na[i], nb[i]); c != 0 {
			return c, true
		}
	}
	if ma[2] != mb[2] {
		return strings.Compare(ma[2], mb[2]), true
	}
	sa, oka := apkSuffixes(ma[3])
	sb, okb := apkSuffixes(mb[3])
	if !oka || !okb {
		return 0, false
	}
	for i := 0; i < len(sa) || i < len(sb); i++ {
		var x, y [2]int
		if i < len(sa) {
			x = sa[i]
		}
		if i < len(sb) {
			y = sb[i]
		}
		if x[0] != y[0] {
			return x[0] - y[0], true
		}
		if x[1] != y[1] {
			return x[1] - y[1], true
		}
	}
	ra, _ := strconv.Atoi(ma[4])
	rb, _ := strconv.Atoi(mb[4])
	return ra - rb, true
}

// apkSuffixes turns "_rc1_p2" into the order and number of each suffix. It
// is false for a suffix it does not know.
func apkSuffixes(s string) ([][2]int, bool) {
	var out [][2]int
	for _, part := range strings.Split(strings.TrimPrefix(s, "_"), "_") {
		if part == "" {
			continue
		}
		word := strings.TrimRight(part, "0123456789")
		if apkSuffix[word] == 0 {
			return nil, false
		}
		n, _ := strconv.Atoi(part[len(word):])
		out = append(out, [2]int{apkSuffix[word], n})
	}
	return out, true
}
