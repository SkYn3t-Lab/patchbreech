// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A hold can be a limit: updates with its name are installed only as far as
// the version something else has on one device, as an agent that must not be
// newer than the server it reports to. It is a hold that comes and goes by
// itself: what is pending is held while its new version is above the one
// over there, and is let go once that device reports a newer one.
//
// The two are different packages, and may come from different makers of
// packages, so only the numbers of the version itself are compared: 4.14.12
// of "4.14.12-1", never the count of the packaging behind it. What cannot be
// compared, or is not there, holds.

// Limit is one limit as an agent is told it.
type Limit struct {
	Pattern string `json:"pattern"`
	// Max is the version that may not be passed, and Of says what has it.
	Max string `json:"max"`
	Of  string `json:"of"`
}

// over is why an update is above the limit, or nothing.
func (l Limit) over(name, target string) string {
	if target == "" || !(Hold{Pattern: l.Pattern}).matches(name) {
		return ""
	}
	most, ok := numbersOf(l.Max)
	if !ok { // what is kept of a version is always one that can be compared
		return "it must not be newer than " + l.Of + ", whose version is not known"
	}
	next, ok := numbersOf(target)
	if !ok {
		return "it must not be newer than " + l.Of + ", at " + l.Max + ", and its own new version cannot be compared with that"
	}
	if compareNumbers(next, most) > 0 {
		return "it must not be newer than " + l.Of + ", which is at " + l.Max
	}
	return ""
}

// versionNumbers is the beginning of a version: an epoch or a "v", which
// are left out, and its numbers.
var versionNumbers = regexp.MustCompile(`^(?:\d+:|[vV])?(\d+(?:\.\d+)*)(.?)`)

// numbersOf is the numbers of a version, "4.14.12" of "1:4.14.12-1". What
// begins with a number a letter follows is a version only when it has a dot,
// as OpenSSH's 9.9p1 does: the sum of an image, 5e1bcd7a, is none.
func numbersOf(version string) ([]string, bool) {
	m := versionNumbers.FindStringSubmatch(version)
	if m == nil {
		return nil, false
	}
	if c := m[2]; c != "" && (c[0]|0x20 >= 'a' && c[0]|0x20 <= 'z') && !strings.Contains(m[1], ".") {
		return nil, false
	}
	return strings.Split(m[1], "."), true
}

// versionThere is the version a device has of something: of a package of
// its own, else of a package in one of its running containers, else the tag
// of a container of that name. Where there are several it is the oldest,
// because nothing may be newer than any of them.
func versionThere(name string, own []Package, in *Inside) string {
	oldest := ""
	see := func(v string) {
		this, ok := numbersOf(v)
		if !ok {
			return
		}
		if old, ok := numbersOf(oldest); !ok || compareNumbers(this, old) < 0 {
			oldest = v
		}
	}
	among := func(all []Package) {
		for _, p := range all {
			if strings.EqualFold(p.Name, name) {
				see(p.Version)
			}
		}
	}
	among(own)
	if oldest != "" || in == nil {
		return oldest
	}
	for _, c := range in.Containers {
		among(c.Packages)
	}
	if oldest != "" {
		return oldest
	}
	for _, c := range in.Containers {
		if strings.EqualFold(c.Name, name) {
			image, _, _ := strings.Cut(c.Image, "@")
			if at := strings.LastIndex(image, ":"); at > strings.LastIndex(image, "/") {
				see(image[at+1:])
			}
		}
	}
	return oldest
}

// limitsFrom takes the versions limits go by from a report of the device
// they are read on, before its lists are moved out of it, and says whether
// one changed. A report without a list leaves them as they are. Callers
// hold the lock.
func (p *Portal) limitsFrom(id string, r *Report) bool {
	if r.Software == nil {
		return false
	}
	changed := false
	for i, h := range p.Holds {
		if h.LimitDevice != id {
			continue
		}
		if v := text.Clip(versionThere(h.LimitName, r.Software, r.Inside), 255); v != h.LimitVersion {
			if !changed {
				// A reader may still have the list as it was.
				p.Holds = append([]Hold(nil), p.Holds...)
			}
			p.Holds[i].LimitVersion, changed = v, true
		}
	}
	return changed
}
