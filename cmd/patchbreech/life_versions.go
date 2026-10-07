// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import "strings"

// Three version orders, each written from its publisher's own description
// and checked against the publisher's own tool:
//
//	Debian's, from the Debian Policy Manual, section 5.6.12 ("Version"),
//	https://www.debian.org/doc/debian-policy/ch-controlfields.html#version
//	RPM's, from rpm-version(7),
//	https://rpm.org/docs/6.0.x/man/rpm-version.7
//	Alpine's, from apk-package(5), "version",
//	https://github.com/alpinelinux/apk-tools/blob/master/doc/apk-package.5.scd
//
// Each returns below zero when a is older, zero when the two are the same
// and above zero when a is newer. The second result is false when the
// answer cannot be relied on: one of the two is not a version of that
// kind, or the two differ only in something the publisher does not put in
// order. Then nothing may be concluded from the first.

// lifeIsDigit and lifeIsLetter are for ASCII only, as all three orders are.
func lifeIsDigit(c byte) bool  { return c >= '0' && c <= '9' }
func lifeIsLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// lifeAllDigits says s is one or more digits.
func lifeAllDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// lifeNumCompare orders two runs of digits as numbers of any length. An
// empty run counts as zero.
func lifeNumCompare(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// lifeEpoch takes a leading "digits:" off a version. The epoch is empty
// when there is none.
func lifeEpoch(v string) (epoch, rest string) {
	i := 0
	for i < len(v) && lifeIsDigit(v[i]) {
		i++
	}
	if i > 0 && i < len(v) && v[i] == ':' {
		return v[:i], v[i+1:]
	}
	return "", v
}

// Debian.

// lifeDebSplit takes a Debian version apart into its epoch, upstream
// version and revision. It is false for a string Debian would not accept.
func lifeDebSplit(v string) (epoch, upstream, revision string, ok bool) {
	epoch, rest := lifeEpoch(v)
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !lifeIsDigit(c) && !lifeIsLetter(c) && !strings.ContainsRune(".+~-", rune(c)) {
			return "", "", "", false
		}
	}
	upstream = rest
	if i := strings.LastIndex(rest, "-"); i >= 0 {
		upstream, revision = rest[:i], rest[i+1:]
	}
	if upstream == "" {
		return "", "", "", false
	}
	return epoch, upstream, revision, true
}

// lifeDebWeight is where one character of a non-digit part sorts: a tilde
// before everything, even the end of the part; then the end; then the
// letters; then everything else.
func lifeDebWeight(s string, i int) int {
	switch {
	case i >= len(s):
		return 0
	case s[i] == '~':
		return -1
	case lifeIsLetter(s[i]):
		return int(s[i])
	}
	return int(s[i]) + 256
}

// lifeDebPart orders two upstream versions or two revisions: by turns the
// leading run of non-digits, in the order above, and the leading run of
// digits, as a number.
func lifeDebPart(a, b string) int {
	for a != "" || b != "" {
		i, j := 0, 0
		for i < len(a) && !lifeIsDigit(a[i]) {
			i++
		}
		for j < len(b) && !lifeIsDigit(b[j]) {
			j++
		}
		for k := 0; k < i || k < j; k++ {
			if d := lifeDebWeight(a[:i], k) - lifeDebWeight(b[:j], k); d != 0 {
				return d
			}
		}
		a, b = a[i:], b[j:]
		i, j = 0, 0
		for i < len(a) && lifeIsDigit(a[i]) {
			i++
		}
		for j < len(b) && lifeIsDigit(b[j]) {
			j++
		}
		if d := lifeNumCompare(a[:i], b[:j]); d != 0 {
			return d
		}
		a, b = a[i:], b[j:]
	}
	return 0
}

// lifeDebCompare orders two Debian versions.
func lifeDebCompare(a, b string) (int, bool) {
	ea, ua, ra, oka := lifeDebSplit(a)
	eb, ub, rb, okb := lifeDebSplit(b)
	if !oka || !okb {
		return 0, false
	}
	if d := lifeNumCompare(ea, eb); d != 0 {
		return d, true
	}
	if d := lifeDebPart(ua, ub); d != 0 {
		return d, true
	}
	return lifeDebPart(ra, rb), true
}

// RPM.

// lifeRpmSplit takes an RPM version label apart into its epoch, version
// and release. It is false for a string that cannot be one: empty, with
// a space, or with characters outside ASCII, which rpm itself does not
// compare.
func lifeRpmSplit(v string) (epoch, version, release string, hasRelease, ok bool) {
	for i := 0; i < len(v); i++ {
		if v[i] <= ' ' || v[i] > '~' {
			return "", "", "", false, false
		}
	}
	epoch, rest := lifeEpoch(v)
	version = rest
	if i := strings.LastIndex(rest, "-"); i >= 0 {
		version, release, hasRelease = rest[:i], rest[i+1:], true
	}
	if version == "" || (hasRelease && release == "") {
		return "", "", "", false, false
	}
	return epoch, version, release, hasRelease, true
}

// lifeRpmPart orders two versions or two releases a segment at a time. A
// segment is a run of digits or a run of letters; what stands between
// segments only separates them. A tilde makes what follows older than
// nothing at all, a caret makes it newer than nothing but older than a
// further segment, a number is newer than letters, and of two that are
// otherwise the same the one with more segments is newer.
func lifeRpmPart(a, b string) int {
	alnum := func(c byte) bool { return lifeIsDigit(c) || lifeIsLetter(c) }
	for a != "" || b != "" {
		for a != "" && !alnum(a[0]) && a[0] != '~' && a[0] != '^' {
			a = a[1:]
		}
		for b != "" && !alnum(b[0]) && b[0] != '~' && b[0] != '^' {
			b = b[1:]
		}
		ta, tb := a != "" && a[0] == '~', b != "" && b[0] == '~'
		if ta || tb {
			if !ta {
				return 1
			}
			if !tb {
				return -1
			}
			a, b = a[1:], b[1:]
			continue
		}
		ca, cb := a != "" && a[0] == '^', b != "" && b[0] == '^'
		if ca || cb {
			switch {
			case a == "":
				return -1
			case b == "":
				return 1
			case !ca:
				return 1
			case !cb:
				return -1
			}
			a, b = a[1:], b[1:]
			continue
		}
		if a == "" || b == "" {
			break
		}
		number := lifeIsDigit(a[0])
		in := lifeIsLetter
		if number {
			in = lifeIsDigit
		}
		i, j := 0, 0
		for i < len(a) && in(a[i]) {
			i++
		}
		for j < len(b) && in(b[j]) {
			j++
		}
		if j == 0 {
			// A number against letters: the number is newer.
			if number {
				return 1
			}
			return -1
		}
		if number {
			if d := lifeNumCompare(a[:i], b[:j]); d != 0 {
				return d
			}
		} else if d := strings.Compare(a[:i], b[:j]); d != 0 {
			return d
		}
		a, b = a[i:], b[j:]
	}
	switch {
	case a == "" && b == "":
		return 0
	case a != "":
		return 1
	}
	return -1
}

// lifeRpmCompare orders two RPM version labels: by epoch, then version,
// then release. A label without a release is older than the same version
// with one.
func lifeRpmCompare(a, b string) (int, bool) {
	ea, va, ra, hasA, oka := lifeRpmSplit(a)
	eb, vb, rb, hasB, okb := lifeRpmSplit(b)
	if !oka || !okb {
		return 0, false
	}
	if d := lifeNumCompare(ea, eb); d != 0 {
		return d, true
	}
	if d := lifeRpmPart(va, vb); d != 0 {
		return d, true
	}
	switch {
	case hasA && hasB:
		return lifeRpmPart(ra, rb), true
	case hasA:
		return 1, true
	case hasB:
		return -1, true
	}
	return 0, true
}

// Alpine.

// lifeApkSuffix is where each suffix sorts against a version without one,
// which is zero: the first four come before it, the rest after.
var lifeApkSuffix = map[string]int{"alpha": -4, "beta": -3, "pre": -2, "rc": -1, "cvs": 1, "svn": 2, "git": 3, "hg": 4, "p": 5}

// lifeApk is an Alpine version taken apart: numbers joined by dots, an
// optional letter, any number of suffixes such as "_rc1", an optional
// "~hash" and an optional release such as "-r3".
type lifeApk struct {
	numbers  []string
	letter   byte
	suffixes [][2]string // the word and its number
	hash     string
	release  string
	released bool
}

// lifeApkParse reads an Alpine version. It is false for anything else.
func lifeApkParse(v string) (lifeApk, bool) {
	var p lifeApk
	digits := func() string {
		i := 0
		for i < len(v) && lifeIsDigit(v[i]) {
			i++
		}
		d := v[:i]
		v = v[i:]
		return d
	}
	n := digits()
	if n == "" {
		return p, false
	}
	p.numbers = append(p.numbers, n)
	for strings.HasPrefix(v, ".") {
		v = v[1:]
		if n = digits(); n == "" {
			return p, false
		}
		p.numbers = append(p.numbers, n)
	}
	if v != "" && v[0] >= 'a' && v[0] <= 'z' {
		p.letter = v[0]
		v = v[1:]
	}
	for strings.HasPrefix(v, "_") {
		v = v[1:]
		i := 0
		for i < len(v) && v[i] >= 'a' && v[i] <= 'z' {
			i++
		}
		word := v[:i]
		if lifeApkSuffix[word] == 0 {
			return p, false
		}
		v = v[i:]
		p.suffixes = append(p.suffixes, [2]string{word, digits()})
	}
	if strings.HasPrefix(v, "~") {
		i := 1
		for i < len(v) && (lifeIsDigit(v[i]) || v[i] >= 'a' && v[i] <= 'f') {
			i++
		}
		if i == 1 {
			return p, false
		}
		p.hash = v[1:i]
		v = v[i:]
	}
	if strings.HasPrefix(v, "-r") {
		v = v[2:]
		if p.release = digits(); p.release == "" {
			return p, false
		}
		p.released = true
	}
	return p, v == ""
}

// plain says the version has nothing in it whose order Alpine's
// description leaves open: a number after the first written with a
// leading zero ("1.05"), or a hash.
func (p lifeApk) plain() bool {
	for _, n := range p.numbers[1:] {
		if len(n) > 1 && n[0] == '0' {
			return false
		}
	}
	return p.hash == ""
}

// lifeApkCompare orders two Alpine versions. Alpine describes the order
// of the suffixes and no more, so this answers only where the rest is
// plain: numbers compared as numbers, fewer numbers before more, no letter
// before a letter, and releases as numbers. It declines the pairs that
// turn on anything else: a leading zero (apk 2.14 puts 2.03 before 2.1),
// a hash, a letter against a further number, a suffix with a number
// against the same suffix without one, or a release of zero against none.
func lifeApkCompare(a, b string) (int, bool) {
	pa, oka := lifeApkParse(a)
	pb, okb := lifeApkParse(b)
	if !oka || !okb {
		return 0, false
	}
	if a == b {
		return 0, true
	}
	if !pa.plain() || !pb.plain() {
		return 0, false
	}
	for i := 0; i < len(pa.numbers) && i < len(pb.numbers); i++ {
		if d := lifeNumCompare(pa.numbers[i], pb.numbers[i]); d != 0 {
			return d, true
		}
	}
	if d := len(pa.numbers) - len(pb.numbers); d != 0 {
		// The shorter one ends here. If it goes on with a letter, the
		// letter stands against the other's next number.
		shorter := pa
		if d > 0 {
			shorter = pb
		}
		if shorter.letter != 0 {
			return 0, false
		}
		return d, true
	}
	if pa.letter != pb.letter {
		return int(pa.letter) - int(pb.letter), true
	}
	for i := 0; i < len(pa.suffixes) || i < len(pb.suffixes); i++ {
		var wa, wb int
		var na, nb string
		if i < len(pa.suffixes) {
			wa, na = lifeApkSuffix[pa.suffixes[i][0]], pa.suffixes[i][1]
		}
		if i < len(pb.suffixes) {
			wb, nb = lifeApkSuffix[pb.suffixes[i][0]], pb.suffixes[i][1]
		}
		if wa != wb {
			return wa - wb, true
		}
		if wa != 0 && (na == "") != (nb == "") {
			// The same suffix with a number and without one: apk does not
			// take "_rc" for "_rc0", and nothing says which comes first.
			return 0, false
		}
		if d := lifeNumCompare(na, nb); d != 0 {
			return d, true
		}
	}
	switch {
	case pa.released && pb.released:
		return lifeNumCompare(pa.release, pb.release), true
	case pa.released && lifeNumCompare(pa.release, "0") > 0:
		return 1, true
	case pb.released && lifeNumCompare(pb.release, "0") > 0:
		return -1, true
	case pa.released || pb.released:
		return 0, false
	}
	return 0, true
}

// lifeOrders is the order for each kind of package that has one here.
var lifeOrders = map[string]func(a, b string) (int, bool){
	"apt": lifeDebCompare,
	"rpm": lifeRpmCompare,
	"apk": lifeApkCompare,
}
