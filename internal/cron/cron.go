// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package cron reads schedules of six fields and says when each is due, and
// gives waits a random part so that many agents do not act together.
package cron

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Schedule is six fields: second minute hour day-of-month month
// day-of-week. Each field takes *, a number, a-b, a list, and /step.
type Schedule struct {
	sec, min, hour, dom, month, dow []bool
	domAny, dowAny                  bool
}

func Parse(spec string) (*Schedule, error) {
	f := strings.Fields(spec)
	if len(f) != 6 {
		return nil, fmt.Errorf("schedule %q needs six fields (second minute hour day month weekday), found %d", spec, len(f))
	}
	c := &Schedule{domAny: f[3] == "*", dowAny: f[5] == "*"}
	var err error
	for i, p := range []struct {
		dst    *[]bool
		lo, hi int
	}{{&c.sec, 0, 59}, {&c.min, 0, 59}, {&c.hour, 0, 23}, {&c.dom, 1, 31}, {&c.month, 1, 12}, {&c.dow, 0, 7}} {
		if *p.dst, err = cronField(f[i], p.lo, p.hi); err != nil {
			return nil, fmt.Errorf("schedule %q: %w", spec, err)
		}
	}
	c.dow[0] = c.dow[0] || c.dow[7] // both 0 and 7 mean Sunday
	return c, nil
}

func cronField(s string, lo, hi int) ([]bool, error) {
	set := make([]bool, hi+1)
	for _, part := range strings.Split(s, ",") {
		rng, stepText, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("bad step in %q", part)
			}
			step = n
		}
		a, b := lo, hi
		if rng != "*" {
			from, to, isRange := strings.Cut(rng, "-")
			n, err := strconv.Atoi(from)
			if err != nil {
				return nil, fmt.Errorf("bad value %q", part)
			}
			a, b = n, n
			if isRange {
				if b, err = strconv.Atoi(to); err != nil {
					return nil, fmt.Errorf("bad range %q", part)
				}
			} else if hasStep {
				b = hi
			}
		}
		if a < lo || b > hi || a > b {
			return nil, fmt.Errorf("%q is outside %d-%d", part, lo, hi)
		}
		for v := a; v <= b; v += step {
			set[v] = true
		}
	}
	return set, nil
}

// Next returns the first matching time strictly after t, or the zero time
// if the schedule can never match (the 31st of February, say).
func (c *Schedule) Next(t time.Time) time.Time {
	t = t.Truncate(time.Second).Add(time.Second)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		y, mo, d := t.Date()
		switch {
		case !c.month[mo]:
			t = time.Date(y, mo+1, 1, 0, 0, 0, 0, t.Location())
		case !c.dayMatches(t):
			t = time.Date(y, mo, d+1, 0, 0, 0, 0, t.Location())
		case !c.hour[t.Hour()]:
			t = time.Date(y, mo, d, t.Hour()+1, 0, 0, 0, t.Location())
		case !c.min[t.Minute()]:
			t = time.Date(y, mo, d, t.Hour(), t.Minute()+1, 0, 0, t.Location())
		case !c.sec[t.Second()]:
			t = t.Add(time.Second)
		default:
			return t
		}
	}
	return time.Time{}
}

// dayMatches follows cron's rule: when both the day of the month and the
// weekday are restricted, either one matching is enough.
func (c *Schedule) dayMatches(t time.Time) bool {
	dom, dow := c.dom[t.Day()], c.dow[t.Weekday()]
	if c.domAny || c.dowAny {
		return dom && dow
	}
	return dom || dow
}
